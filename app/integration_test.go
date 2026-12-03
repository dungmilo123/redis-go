package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// startServer runs the real connection handler behind an accept loop
// (the same loop main uses) on a free port; main itself hardcodes :6379.
func startServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleConn(conn, store)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String()
}

type client struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
}

func dial(t *testing.T, addr string) *client {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return &client{t: t, conn: conn, r: bufio.NewReader(conn)}
}

func encodeCmd(args ...string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&sb, "$%d\r\n%s\r\n", len(a), a)
	}
	return sb.String()
}

// send writes a raw payload and returns the raw reply for one RESP value.
func (c *client) send(payload string) string {
	c.t.Helper()
	c.conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(c.conn, payload); err != nil {
		c.t.Fatal(err)
	}
	return c.readReply()
}

func (c *client) readReply() string {
	c.t.Helper()

	line, err := c.r.ReadString('\n')
	if err != nil {
		c.t.Fatalf("read: %v", err)
	}

	switch line[0] {
	case '$':
		var n int
		if _, err := fmt.Sscanf(line, "$%d\r\n", &n); err != nil {
			c.t.Fatalf("bad bulk header %q", line)
		}

		if n >= 0 {
			buf := make([]byte, n+2)
			if _, err := io.ReadFull(c.r, buf); err != nil {
				c.t.Fatal(err)
			}
			line += string(buf)
		}

	case '*':
		var n int
		if _, err := fmt.Sscanf(line, "*%d\r\n", &n); err != nil {
			c.t.Fatalf("bad array header %q", line)
		}

		for i := 0; i < n; i++ {
			line += c.readReply()
		}
	}

	return line
}

func (c *client) cmd(args ...string) string {
	c.t.Helper()
	return c.send(encodeCmd(args...))
}

func TestIntegrationBasics(t *testing.T) {
	c := dial(t, startServer(t))
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"ping", []string{"PING"}, "+PONG\r\n"},
		{"ping lowercase", []string{"ping"}, "+PONG\r\n"},
		{"ping message", []string{"PING", "yo"}, "$2\r\nyo\r\n"},
		{"echo", []string{"ECHO", "hello world"}, "$11\r\nhello world\r\n"},
		{"echo wrong args", []string{"ECHO"}, "-ERR wrong number of arguments for 'echo' command\r\n"},
		{"get missing", []string{"GET", "nope"}, "$-1\r\n"},
		{"set", []string{"SET", "foo", "bar"}, "+OK\r\n"},
		{"get", []string{"GET", "foo"}, "$3\r\nbar\r\n"},
		{"set NX existing", []string{"SET", "foo", "baz", "NX"}, "$-1\r\n"},
		{"set XX existing", []string{"SET", "foo", "baz", "XX"}, "+OK\r\n"},
		{"get after XX", []string{"GET", "foo"}, "$3\r\nbaz\r\n"},
		{"set syntax error", []string{"SET", "foo", "x", "BOGUS"}, "-ERR syntax error\r\n"},
		{"unknown", []string{"NOPE"}, "-ERR unknown command 'NOPE'\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := c.cmd(tt.args...); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIntegrationPipelined(t *testing.T) {
	c := dial(t, startServer(t))
	got := c.send(encodeCmd("PING") + encodeCmd("ECHO", "a"))
	if got != "+PONG\r\n" {
		t.Fatalf("first reply %q", got)
	}
	if got := c.readReply(); got != "$1\r\na\r\n" {
		t.Fatalf("second reply %q", got)
	}
}

func TestIntegrationSharedAcrossConnections(t *testing.T) {
	addr := startServer(t)
	a, b := dial(t, addr), dial(t, addr)
	if got := a.cmd("SET", "shared", "1"); got != "+OK\r\n" {
		t.Fatalf("SET = %q", got)
	}
	if got := b.cmd("GET", "shared"); got != "$1\r\n1\r\n" {
		t.Fatalf("GET = %q", got)
	}
}

func TestIntegrationExpiry(t *testing.T) {
	for _, opt := range []string{"PX", "EX"} {
		t.Run(opt, func(t *testing.T) {
			c := dial(t, startServer(t))
			ttl := "30"
			if opt == "EX" {
				ttl = "1"
			}
			if got := c.cmd("SET", "k", "v", opt, ttl); got != "+OK\r\n" {
				t.Fatalf("SET = %q", got)
			}
			deadline := time.Now().Add(10 * time.Second)
			for {
				got := c.cmd("GET", "k")
				if got == "$-1\r\n" {
					return
				}
				if got != "$1\r\nv\r\n" {
					t.Fatalf("GET = %q", got)
				}
				if time.Now().After(deadline) {
					t.Fatal("key did not expire")
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}

func TestIntegrationLongExpiryKeepsKey(t *testing.T) {
	c := dial(t, startServer(t))
	c.cmd("SET", "k", "v", "EX", "3600")
	if got := c.cmd("GET", "k"); got != "$1\r\nv\r\n" {
		t.Fatalf("GET = %q", got)
	}
}

func TestIntegrationMalformedClosesConnection(t *testing.T) {
	c := dial(t, startServer(t))
	c.conn.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c.conn, "+not-a-command\r\n")
	if _, err := c.r.ReadString('\n'); err == nil {
		t.Fatal("expected connection to be closed")
	}
}

func TestIntegrationLists(t *testing.T) {
	c := dial(t, startServer(t))

	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "RPUSH creates list",
			args: []string{"RPUSH", "k", "a", "b", "c"},
			want: ":3\r\n",
		},
		{
			name: "LRANGE entire list",
			args: []string{"LRANGE", "k", "0", "-1"},
			want: "*3\r\n$1\r\na\r\n$1\r\nb\r\n$1\r\nc\r\n",
		},
		{
			name: "LRANGE negative indexes",
			args: []string{"LRANGE", "k", "-2", "-1"},
			want: "*2\r\n$1\r\nb\r\n$1\r\nc\r\n",
		},
		{
			name: "RPUSH appends",
			args: []string{"RPUSH", "k", "d"},
			want: ":4\r\n",
		},
		{
			name: "LRANGE after append",
			args: []string{"LRANGE", "k", "0", "-1"},
			want: "*4\r\n$1\r\na\r\n$1\r\nb\r\n$1\r\nc\r\n$1\r\nd\r\n",
		},
		{
			name: "missing list",
			args: []string{"LRANGE", "missing", "0", "-1"},
			want: "*0\r\n",
		},
		{
			name: "GET on list",
			args: []string{"GET", "k"},
			want: "-WRONGTYPE Operation against a key holding the wrong kind of value\r\n",
		},
		{
			name: "SET overwrites list",
			args: []string{"SET", "k", "hello"},
			want: "+OK\r\n",
		},
		{
			name: "GET after overwrite",
			args: []string{"GET", "k"},
			want: "$5\r\nhello\r\n",
		},
		{
			name: "LRANGE on string",
			args: []string{"LRANGE", "k", "0", "-1"},
			want: "-WRONGTYPE Operation against a key holding the wrong kind of value\r\n",
		},
		{
			name: "RPUSH on string",
			args: []string{"RPUSH", "k", "x"},
			want: "-WRONGTYPE Operation against a key holding the wrong kind of value\r\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := c.cmd(tt.args...)
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
