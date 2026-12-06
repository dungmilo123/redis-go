package main

import (
	"fmt"
	"reflect"
	"testing"
)

// The table and the handlers must agree: every command in the table exists in
// executeCommand, valid calls pass, and every wrong arity is rejected with the
// handler's own message.
func TestCommandTableMatchesExecutor(t *testing.T) {
	for name := range commandToArity {
		reply := executeCommand(NewStore(), []string{name}, false).Response
		if reflect.DeepEqual(reply, ErrorValue(fmt.Sprintf("ERR unknown command '%s'", name))) {
			t.Fatalf("%s is in commandToArity but executeCommand does not know it", name)
		}
	}

	validArity := [][]string{
		{"PING"},
		{"PING", "hi"},
		{"ECHO", "a"},
		{"GET", "k"},
		{"SET", "k", "v"},
		{"SET", "k", "v", "EX", "10"},
		{"RPUSH", "k", "a", "b"},
		{"LPUSH", "k", "a"},
		{"LPOP", "k"},
		{"LPOP", "k", "2"},
		{"LRANGE", "k", "0", "-1"},
		{"LLEN", "k"},
		{"BLPOP", "k", "0"},
		{"BLPOP", "a", "b", "0"},
		{"INCR", "k"},
	}
	for _, args := range validArity {
		if reply, ok := checkCommand(args); !ok {
			t.Fatalf("%v: checkCommand rejected a valid call: %+v", args, reply)
		}
	}

	wrongArity := [][]string{
		{"ECHO"},
		{"ECHO", "a", "b"},
		{"GET"},
		{"GET", "a", "b"},
		{"SET", "k"},
		{"RPUSH", "k"},
		{"LPUSH", "k"},
		{"LPOP"},
		{"LRANGE", "k", "0"},
		{"LRANGE", "k", "0", "1", "x"},
		{"LLEN"},
		{"LLEN", "a", "b"},
		{"BLPOP", "k"},
		{"INCR"},
		{"INCR", "a", "b"},
	}
	for _, args := range wrongArity {
		want, ok := checkCommand(args)
		if ok {
			t.Fatalf("%v: checkCommand accepted a wrong number of arguments", args)
		}
		if got := executeCommand(NewStore(), args, false).Response; !reflect.DeepEqual(got, want) {
			t.Fatalf("%v: table says %+v, handler says %+v", args, want, got)
		}
	}
}
