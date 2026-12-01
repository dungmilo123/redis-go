package main

import (
	"fmt"
	"strings"
)

func executeCommand(store *Store, args []string) RESPValue {
	if len(args) == 0 {
		return ErrorValue("ERR empty command")
	}

	command := strings.ToUpper(args[0])

	switch command {
	case "PING":
		return handlePing(args[1:])

	case "ECHO":
		return handleEcho(args[1:])

	case "SET":
		return handleSet(store, args[1:])

	case "GET":
		return handleGet(store, args[1:])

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

func handleSet(store *Store, args []string) RESPValue{
	if len(args) != 2 {
		return ErrorValue(
			"ERR wrong number of arguments for 'set' command",
		)
	}

	key := args[0]
	value := args[1]

	store.Set(key, value)

	return Simple("OK")
}

func handleGet(store *Store, args []string) RESPValue{
	if len(args) != 1 {
		return ErrorValue(
			"ERR wrong number of arguments for 'get' command",
		)
	}

	key := args[0]
	value, exists := store.Get(key)
	if !exists{
		return NullBulk()
	}

	return Bulk(value)
}
