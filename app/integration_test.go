package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// startServer runs the real connection handler behind the production accept
// loop on a free port; main itself hardcodes :6379.
func startServer(t *testing.T) string {
	t.Helper()
	return startServerWithClock(t, time.Now)
}

// startServerWithClock serves from a store driven by now, so wire-level tests
// can advance expiry without wall-clock waits.
func startServerWithClock(t *testing.T, now func() time.Time) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	store := newStoreWithClock(now)
	server := NewServer(store)

	go server.Run()
	go serve(ln, server)
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String()
}

// flakyListener fails its first accepts with a transient error, then delegates
// to the real listener, mimicking fd exhaustion under connection pressure.
type flakyListener struct {
	net.Listener
	failures int
}

func (l *flakyListener) Accept() (net.Conn, error) {
	if l.failures > 0 {
		l.failures--
		return nil, errors.New("accept: resource temporarily unavailable")
	}
	return l.Listener.Accept()
}

// A failed accept must not end the loop: clients arriving after transient
// accept errors are still served.
func TestServeRetriesAcceptErrors(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	server := NewServer(NewStore())
	go server.Run()
	go serve(&flakyListener{Listener: ln, failures: 3}, server)

	c := dial(t, ln.Addr().String())
	if got := c.cmd("PING"); got != "+PONG\r\n" {
		t.Fatalf("PING after transient accept errors = %q, want +PONG", got)
	}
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
	tests := []struct {
		opt     string
		ttl     string
		advance time.Duration
	}{
		{"PX", "30", 31 * time.Millisecond},
		{"EX", "1", time.Second + time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.opt, func(t *testing.T) {
			clock := newFakeClock()
			c := dial(t, startServerWithClock(t, clock.Now))
			if got := c.cmd("SET", "k", "v", tt.opt, tt.ttl); got != "+OK\r\n" {
				t.Fatalf("SET = %q", got)
			}
			if got := c.cmd("GET", "k"); got != "$1\r\nv\r\n" {
				t.Fatalf("GET before TTL = %q, want v", got)
			}
			clock.Advance(tt.advance)
			if got := c.cmd("GET", "k"); got != "$-1\r\n" {
				t.Fatalf("GET past TTL = %q, want null bulk", got)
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
	if got, err := c.r.ReadString('\n'); err != nil || got != "-ERR Protocol error\r\n" {
		t.Fatalf("first read = %q, %v; want protocol error reply", got, err)
	}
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

func TestIntegrationSets(t *testing.T) {
	c := dial(t, startServer(t))

	const wrongType = "-WRONGTYPE Operation against a key holding the wrong kind of value\r\n"

	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "SADD creates set",
			args: []string{"SADD", "s", "a", "b", "a"},
			want: ":2\r\n",
		},
		{
			name: "SADD adds only new members",
			args: []string{"SADD", "s", "b", "c"},
			want: ":1\r\n",
		},
		{
			name: "SCARD counts members",
			args: []string{"SCARD", "s"},
			want: ":3\r\n",
		},
		{
			name: "SISMEMBER present",
			args: []string{"SISMEMBER", "s", "c"},
			want: ":1\r\n",
		},
		{
			name: "SISMEMBER absent member",
			args: []string{"SISMEMBER", "s", "z"},
			want: ":0\r\n",
		},
		{
			name: "SISMEMBER missing key",
			args: []string{"SISMEMBER", "missing", "a"},
			want: ":0\r\n",
		},
		{
			name: "SREM ignores absent members",
			args: []string{"SREM", "s", "a", "z"},
			want: ":1\r\n",
		},
		{
			name: "SCARD after SREM",
			args: []string{"SCARD", "s"},
			want: ":2\r\n",
		},
		{
			name: "SREM last members delete key",
			args: []string{"SREM", "s", "b", "c"},
			want: ":2\r\n",
		},
		{
			name: "SCARD after delete",
			args: []string{"SCARD", "s"},
			want: ":0\r\n",
		},
		{
			name: "SCARD missing key",
			args: []string{"SCARD", "missing"},
			want: ":0\r\n",
		},
		{
			name: "SMEMBERS deleted set",
			args: []string{"SMEMBERS", "s"},
			want: "*0\r\n",
		},
		{
			name: "SISMEMBER after delete",
			args: []string{"SISMEMBER", "s", "b"},
			want: ":0\r\n",
		},
		{
			name: "SET creates string",
			args: []string{"SET", "string", "v"},
			want: "+OK\r\n",
		},
		{
			name: "SADD on string",
			args: []string{"SADD", "string", "a"},
			want: wrongType,
		},
		{
			name: "SISMEMBER on string",
			args: []string{"SISMEMBER", "string", "a"},
			want: wrongType,
		},
		{
			name: "SREM on string",
			args: []string{"SREM", "string", "a"},
			want: wrongType,
		},
		{
			name: "SMEMBERS on string",
			args: []string{"SMEMBERS", "string"},
			want: wrongType,
		},
		{
			name: "SCARD on string",
			args: []string{"SCARD", "string"},
			want: wrongType,
		},
		{
			name: "SADD creates second set",
			args: []string{"SADD", "s2", "a"},
			want: ":1\r\n",
		},
		{
			name: "SMEMBERS single member",
			args: []string{"SMEMBERS", "s2"},
			want: "*1\r\n$1\r\na\r\n",
		},
		{
			name: "SCARD single member",
			args: []string{"SCARD", "s2"},
			want: ":1\r\n",
		},
		{
			name: "GET on set",
			args: []string{"GET", "s2"},
			want: wrongType,
		},
		{
			name: "LPUSH on set",
			args: []string{"LPUSH", "s2", "x"},
			want: wrongType,
		},
		{
			name: "SET overwrites set",
			args: []string{"SET", "s2", "hello"},
			want: "+OK\r\n",
		},
		{
			name: "SISMEMBER after overwrite",
			args: []string{"SISMEMBER", "s2", "a"},
			want: wrongType,
		},
		{
			name: "SMEMBERS after overwrite",
			args: []string{"SMEMBERS", "s2"},
			want: wrongType,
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

func TestIntegrationTransaction(t *testing.T) {
	c := dial(t, startServer(t))
	steps := []struct {
		args []string
		want string
	}{
		{[]string{"EXEC"}, "-ERR EXEC without MULTI\r\n"},
		{[]string{"MULTI"}, "+OK\r\n"},
		{[]string{"MULTI"}, "-ERR MULTI calls can not be nested\r\n"},
		{[]string{"SET", "a", "1"}, "+QUEUED\r\n"},
		{[]string{"RPUSH", "l", "x"}, "+QUEUED\r\n"},
		{[]string{"EXEC"}, "*2\r\n+OK\r\n:1\r\n"},
		{[]string{"EXEC"}, "-ERR EXEC without MULTI\r\n"},
		{[]string{"MULTI"}, "+OK\r\n"},
		{[]string{"EXEC"}, "*0\r\n"},
	}
	for i, st := range steps {
		if got := c.cmd(st.args...); got != st.want {
			t.Fatalf("step %d %v: got %q, want %q", i, st.args, got, st.want)
		}
	}
}

func TestIntegrationTransactionStateIsPerConnection(t *testing.T) {
	addr := startServer(t)
	a, b := dial(t, addr), dial(t, addr)

	a.cmd("MULTI")
	if got := a.cmd("SET", "k", "from-a"); got != "+QUEUED\r\n" {
		t.Fatalf("A SET = %q", got)
	}
	if got := b.cmd("SET", "k", "from-b"); got != "+OK\r\n" {
		t.Fatalf("B SET = %q (B must not be in A's transaction)", got)
	}
	if got := b.cmd("GET", "k"); got != "$6\r\nfrom-b\r\n" {
		t.Fatalf("B GET before EXEC = %q (A's SET ran early)", got)
	}

	if got := a.cmd("EXEC"); got != "*1\r\n+OK\r\n" {
		t.Fatalf("A EXEC = %q", got)
	}
	if got := b.cmd("GET", "k"); got != "$6\r\nfrom-a\r\n" {
		t.Fatalf("B GET after EXEC = %q", got)
	}
}

func TestIntegrationDiscard(t *testing.T) {
	c := dial(t, startServer(t))
	steps := []struct {
		args []string
		want string
	}{
		{[]string{"SET", "a", "1"}, "+OK\r\n"},
		{[]string{"MULTI"}, "+OK\r\n"},
		{[]string{"SET", "a", "2"}, "+QUEUED\r\n"},
		{[]string{"DISCARD"}, "+OK\r\n"},
		{[]string{"GET", "a"}, "$1\r\n1\r\n"},
		{[]string{"DISCARD"}, "-ERR DISCARD without MULTI\r\n"},
		{[]string{"EXEC"}, "-ERR EXEC without MULTI\r\n"},
	}
	for i, st := range steps {
		if got := c.cmd(st.args...); got != st.want {
			t.Fatalf("step %d %v: got %q, want %q", i, st.args, got, st.want)
		}
	}
}

func TestIntegrationIncr(t *testing.T) {
	c := dial(t, startServer(t))
	steps := []struct {
		args []string
		want string
	}{
		{[]string{"INCR", "c"}, ":1\r\n"},
		{[]string{"INCR", "c"}, ":2\r\n"},
		{[]string{"GET", "c"}, "$1\r\n2\r\n"},
		{[]string{"SET", "s", "abc"}, "+OK\r\n"},
		{[]string{"INCR", "s"}, "-ERR value is not an integer or out of range\r\n"},
		{[]string{"RPUSH", "l", "x"}, ":1\r\n"},
		{[]string{"INCR", "l"}, "-WRONGTYPE Operation against a key holding the wrong kind of value\r\n"},
		{[]string{"INCR"}, "-ERR wrong number of arguments for 'incr' command\r\n"},
	}
	for i, st := range steps {
		if got := c.cmd(st.args...); got != st.want {
			t.Fatalf("step %d %v: got %q, want %q", i, st.args, got, st.want)
		}
	}
}

// Several clients INCR the same key at once: every reply must be a distinct
// value and the final count must equal the total number of increments.
func TestIntegrationConcurrentIncr(t *testing.T) {
	const clients, perClient = 8, 200
	addr := startServer(t)

	conns := make([]net.Conn, clients)
	for i := range conns {
		conns[i] = dial(t, addr).conn
	}

	replies := make(chan string, clients*perClient)
	errs := make(chan error, clients)
	var wg sync.WaitGroup
	for _, conn := range conns {
		wg.Add(1)
		go func(conn net.Conn) {
			defer wg.Done()
			conn.SetDeadline(time.Now().Add(10 * time.Second))
			r := bufio.NewReader(conn)
			for range perClient {
				if _, err := io.WriteString(conn, encodeCmd("INCR", "counter")); err != nil {
					errs <- err
					return
				}
				line, err := r.ReadString('\n')
				if err != nil {
					errs <- err
					return
				}
				replies <- line
			}
		}(conn)
	}
	wg.Wait()
	close(errs)
	close(replies)
	for err := range errs {
		t.Fatal(err)
	}

	seen := make(map[string]bool, clients*perClient)
	for line := range replies {
		if seen[line] {
			t.Fatalf("duplicate INCR reply %q: two increments saw the same value", line)
		}
		seen[line] = true
	}
	if len(seen) != clients*perClient {
		t.Fatalf("got %d replies, want %d", len(seen), clients*perClient)
	}

	want := fmt.Sprintf("%d", clients*perClient)
	if got := dial(t, addr).cmd("GET", "counter"); got != fmt.Sprintf("$%d\r\n%s\r\n", len(want), want) {
		t.Fatalf("final GET = %q, want %s", got, want)
	}
}

func TestIntegrationTransactionErrors(t *testing.T) {
	c := dial(t, startServer(t))
	steps := []struct {
		args []string
		want string
	}{
		// Queue-time error: rejected at once, EXEC aborts and runs nothing.
		{[]string{"MULTI"}, "+OK\r\n"},
		{[]string{"SET", "x", "1"}, "+QUEUED\r\n"},
		{[]string{"SET", "a"}, "-ERR wrong number of arguments for 'set' command\r\n"},
		{[]string{"EXEC"}, "-EXECABORT Transaction discarded because of previous errors.\r\n"},
		{[]string{"GET", "x"}, "$-1\r\n"},
		// Run-time error: fills its slot, the other commands still run.
		{[]string{"SET", "s", "abc"}, "+OK\r\n"},
		{[]string{"MULTI"}, "+OK\r\n"},
		{[]string{"INCR", "s"}, "+QUEUED\r\n"},
		{[]string{"SET", "b", "1"}, "+QUEUED\r\n"},
		{[]string{"EXEC"}, "*2\r\n-ERR value is not an integer or out of range\r\n+OK\r\n"},
		{[]string{"GET", "b"}, "$1\r\n1\r\n"},
	}
	for i, st := range steps {
		if got := c.cmd(st.args...); got != st.want {
			t.Fatalf("step %d %v: got %q, want %q", i, st.args, got, st.want)
		}
	}
}

func TestIntegrationBLPopInsideExec(t *testing.T) {
	addr := startServer(t)
	c := dial(t, addr)

	steps := []struct {
		args []string
		want string
	}{
		// Empty list: nil array in its slot, no waiting.
		{[]string{"MULTI"}, "+OK\r\n"},
		{[]string{"BLPOP", "queue", "0"}, "+QUEUED\r\n"},
		{[]string{"EXEC"}, "*1\r\n*-1\r\n"},
		// A leftover waiter would consume the next push; the list must keep it.
		{[]string{"LPUSH", "queue", "v"}, ":1\r\n"},
		{[]string{"LRANGE", "queue", "0", "-1"}, "*1\r\n$1\r\nv\r\n"},
		// With data present the batch still pops it.
		{[]string{"RPUSH", "jobs", "x"}, ":1\r\n"},
		{[]string{"MULTI"}, "+OK\r\n"},
		{[]string{"BLPOP", "jobs", "0"}, "+QUEUED\r\n"},
		{[]string{"EXEC"}, "*1\r\n*2\r\n$4\r\njobs\r\n$1\r\nx\r\n"},
	}
	for i, st := range steps {
		start := time.Now()
		got := c.cmd(st.args...)
		if st.args[0] == "EXEC" && time.Since(start) > 2*time.Second {
			t.Fatalf("step %d %v: EXEC took %v; BLPOP must not block inside a transaction", i, st.args, time.Since(start))
		}
		if got != st.want {
			t.Fatalf("step %d %v: got %q, want %q", i, st.args, got, st.want)
		}
	}
}

// readInt reads one RESP integer line, e.g. ":42\r\n".
func readInt(r *bufio.Reader) (int64, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return 0, err
	}
	line = strings.TrimSuffix(line, "\r\n")
	if !strings.HasPrefix(line, ":") {
		return 0, fmt.Errorf("want an integer reply, got %q", line)
	}
	return strconv.ParseInt(line[1:], 10, 64)
}

func TestIntegrationExecIsAtomic(t *testing.T) {
	const clients, perClient = 8, 100
	addr := startServer(t)

	errs := make(chan error, clients)
	var wg sync.WaitGroup
	for range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, err := net.Dial("tcp", addr)
			if err != nil {
				errs <- err
				return
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(20 * time.Second))
			r := bufio.NewReader(conn)
			for range perClient {
				payload := encodeCmd("MULTI") + encodeCmd("INCR", "c") + encodeCmd("INCR", "c") + encodeCmd("EXEC")
				if _, err := io.WriteString(conn, payload); err != nil {
					errs <- err
					return
				}
				for range 3 { // +OK, the two QUEUED INCRs run at EXEC
					if _, err := r.ReadString('\n'); err != nil {
						errs <- err
						return
					}
				}
				header, err := r.ReadString('\n')
				if err != nil {
					errs <- err
					return
				}
				if header != "*2\r\n" {
					errs <- fmt.Errorf("EXEC header %q, want *2", header)
					return
				}
				first, err := readInt(r)
				if err != nil {
					errs <- err
					return
				}
				second, err := readInt(r)
				if err != nil {
					errs <- err
					return
				}
				if second != first+1 {
					errs <- fmt.Errorf("EXEC replied %d, %d; another client ran between the INCRs", first, second)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	want := fmt.Sprintf("%d", 2*clients*perClient)
	if got := dial(t, addr).cmd("GET", "c"); got != fmt.Sprintf("$%d\r\n%s\r\n", len(want), want) {
		t.Fatalf("final GET = %q, want %s", got, want)
	}
}
