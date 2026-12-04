package main

import (
	"bufio"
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

	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Println("Error accepting connection: ", err.Error())
			continue
		}
		go handleConn(conn, server)
	}
}
