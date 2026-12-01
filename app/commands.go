package main

import (
	"fmt"
	"strings"
)

func executeCommand(args []string) RESPValue {
	if len(args) == 0 {
		return ErrorValue("ERR empty command")
	}

	command := strings.ToUpper(args[0])

	switch command {
	case "PING":
		return handlePing(args[1:])

	case "ECHO":
		return handleEcho(args[1:])

	default:
		return ErrorValue(
			fmt.Sprintf("ERR unknown command '%s'", args[0]),
		)
	}
}

func handlePing(args []string) RESPValue {
	switch len(args) {
	case 0:
		return Simple("PONG")

	case 1:
		return Bulk(args[0])

	default:
		return ErrorValue("ERR wrong number of arguments for 'ping' command")
	}
}

func handleEcho(args []string) RESPValue {
	if len(args) != 1 {
		return ErrorValue("ERR wrong number of arguments for 'echo' command")
	}

	return Bulk(args[0])
}
