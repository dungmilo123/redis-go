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
// Failed accepts are retried after a short pause; it returns once ln is closed.
func serve(ln net.Listener, server *Server) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(5 * time.Millisecond)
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
