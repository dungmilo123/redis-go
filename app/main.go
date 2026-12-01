package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
)

func handleConn(conn net.Conn, store *Store) {
	defer conn.Close()

	r := bufio.NewReader(conn)

	for {
		args, err := readCommand(r)

		if err != nil {
			if err != io.EOF {
				return
			}

			_ = writeRESP(conn, ErrorValue("ERR Protocol error"))
			return
		}

		response := executeCommand(store, args)

		if err := writeRESP(conn, response); err != nil {
			return
		}
	}
}

func main() {
	// You can use print statements as follows for debugging, they'll be visible when running tests.
	fmt.Println("Logs from your program will appear here!")
	listener, err := net.Listen("tcp", "0.0.0.0:6379")
	if err != nil {
		fmt.Println("Failed to bind to port 6379")
		os.Exit(1)
	}
	defer listener.Close()

	store := NewStore()
	
	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Println("Error accepting connection: ", err.Error())
			continue
		}
		go handleConn(conn, store)
	}
}
