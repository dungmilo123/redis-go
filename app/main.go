package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

// acceptRetryDelay slows the accept loop after a failed accept so a persistent
// failure such as EMFILE does not spin the CPU.
const acceptRetryDelay = 5 * time.Millisecond

// acceptErrorLogger writes at most one diagnostic per second and counts the
// failures it suppressed in between.
type acceptErrorLogger struct {
	w          io.Writer
	now        func() time.Time
	lastLogged time.Time
	suppressed int
}

func (l *acceptErrorLogger) log(err error) {
	now := l.now()
	if !l.lastLogged.IsZero() && now.Sub(l.lastLogged) < time.Second {
		l.suppressed++
		return
	}
	if l.suppressed > 0 {
		fmt.Fprintf(l.w, "Error accepting connection: %v (%d similar errors suppressed)\n", err, l.suppressed)
	} else {
		fmt.Fprintf(l.w, "Error accepting connection: %v\n", err)
	}
	l.lastLogged = now
	l.suppressed = 0
}

func handleConn(conn net.Conn, server *Server) {
	defer conn.Close()

	session := NewSession(server)
	r := bufio.NewReader(conn)

	for {
		args, err := readCommand(r)

		if err != nil {
			if err == io.EOF {
				return // normal disconenct
			}

			_ = writeRESP(conn, ErrorValue("ERR Protocol error"))
			return
		}

		response := session.ProcessCommand(args)

		if err := writeRESP(conn, response); err != nil {
			return
		}
	}
}

// serve accepts connections from ln, dedicating a goroutine to each client.
// Failed accepts are retried after a short pause. It returns once ln is
// closed.
func serve(ln net.Listener, server *Server) {
	logger := &acceptErrorLogger{w: os.Stdout, now: time.Now}
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			logger.log(err)
			time.Sleep(acceptRetryDelay)
			continue
		}
		go handleConn(conn, server)
	}
}

func main() {
	listener, err := net.Listen("tcp", "0.0.0.0:6379")
	if err != nil {
		fmt.Println("Failed to bind to port 6379")
		os.Exit(1)
	}
	defer listener.Close()

	store := NewStore()
	server := NewServer(store)
	go server.Run()

	serve(listener, server)
}
