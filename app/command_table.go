package main

import (
	"fmt"
	"strings"
)

var commandToArity = map[string]int{
	"PING":   -1,
	"ECHO":   2,
	"SET":    -3,
	"GET":    2,
	"RPUSH":  -3,
	"LPUSH":  -3,
	"LRANGE": 4,
	"LLEN":   2,
	"LPOP":   -2,
	"BLPOP":  -3,
	"INCR":   2,
}

func checkCommand(args []string) (RESPValue, bool) {
	cmdName := strings.ToUpper(args[0])
	// check if args[0] is the supported command or not
	cmdArrity, exists := commandToArity[cmdName]
	if !exists {
		// return the exact value that the client send, so args[0]
		return ErrorValue(fmt.Sprintf("ERR unknown command '%s'", args[0])), false
	}

	if cmdArrity > 0 && len(args) != cmdArrity {
		return ErrorValue(fmt.Sprintf("ERR wrong number of arguments for '%s' command", strings.ToLower(args[0]))), false
	}

	if cmdArrity < 0 && len(args) < -cmdArrity {
		return ErrorValue(fmt.Sprintf("ERR wrong number of arguments for '%s' command", strings.ToLower(args[0]))), false
	}
	return Simple("QUEUED"), true
}
