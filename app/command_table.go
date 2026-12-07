package main

import (
	"fmt"
	"strings"
)

// commandEntry is one row of the command table: the command's canonical name,
// its Redis arity (positive: exact argument count including the command name;
// negative: minimum argument count), and the handler that runs it. The handler
// receives args without the command name.
type commandEntry struct {
	name  string
	arity int
	run   func(store *Store, args []string, isInBatchMode bool) CommandResult
}

// commandTable is the single source of truth for both normal dispatch and MULTI
// queue-time validation. The transaction verbs (MULTI, DISCARD, EXEC, WATCH,
// UNWATCH) live in Session.ProcessCommand and are deliberately absent here.
var commandTable = map[string]commandEntry{
	"PING":   {name: "PING", arity: -1, run: handlePing},
	"ECHO":   {name: "ECHO", arity: 2, run: handleEcho},
	"SET":    {name: "SET", arity: -3, run: handleSet},
	"GET":    {name: "GET", arity: 2, run: handleGet},
	"RPUSH":  {name: "RPUSH", arity: -3, run: handleRPush},
	"LPUSH":  {name: "LPUSH", arity: -3, run: handleLPush},
	"LPOP":   {name: "LPOP", arity: -2, run: handleLPop},
	"LRANGE": {name: "LRANGE", arity: 4, run: handleLRange},
	"LLEN":   {name: "LLEN", arity: 2, run: handleLLen},
	"BLPOP":  {name: "BLPOP", arity: -3, run: handleBLPop},
	"INCR":   {name: "INCR", arity: 2, run: handleIncr},
}

func lookupCommand(name string) (commandEntry, bool) {
	entry, ok := commandTable[strings.ToUpper(name)]
	return entry, ok
}

// arityOK reports whether a command line of argc words, the command name
// included, satisfies the entry's Redis arity.
func arityOK(entry commandEntry, argc int) bool {
	if entry.arity > 0 {
		return argc == entry.arity
	}
	return argc >= -entry.arity
}

func arityError(name string) RESPValue {
	return ErrorValue(fmt.Sprintf(
		"ERR wrong number of arguments for '%s' command",
		strings.ToLower(name),
	))
}

// checkCommand validates a command against the table before it is queued inside
// MULTI, returning QUEUED and true when the command may be queued.
func checkCommand(args []string) (RESPValue, bool) {
	entry, ok := lookupCommand(args[0])
	if !ok {
		// echo the client's spelling, exactly as executeCommand does
		return ErrorValue(fmt.Sprintf("ERR unknown command '%s'", args[0])), false
	}
	if !arityOK(entry, len(args)) {
		return arityError(entry.name), false
	}
	return Simple("QUEUED"), true
}
