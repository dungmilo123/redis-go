package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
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
// It returns nil once the listener is closed and the accept error otherwise.
func serve(ln net.Listener, server *Server) error {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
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

	if err := serve(listener, server); err != nil {
		fmt.Println("Error accepting connection: ", err.Error())
		os.Exit(1)
	}
}
