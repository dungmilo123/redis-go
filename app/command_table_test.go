package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// everyCommand is the full dispatchable command set. The transaction verbs live
// in Session.ProcessCommand and are asserted absent from the table below.
var everyCommand = []string{
	"PING",
	"ECHO",
	"SET",
	"GET",
	"RPUSH",
	"LPUSH",
	"LPOP",
	"LRANGE",
	"LLEN",
	"BLPOP",
	"INCR",
	"SADD",
	"SISMEMBER",
	"SREM",
	"SMEMBERS",
	"SCARD",
	"ZADD",
	"ZSCORE",
	"ZCARD",
}

var transactionVerbs = []string{"MULTI", "DISCARD", "EXEC", "WATCH", "UNWATCH"}

// validCall is the shortest legal command line for each command.
var validCall = map[string][]string{
	"PING":      {"PING"},
	"ECHO":      {"ECHO", "a"},
	"SET":       {"SET", "k", "v"},
	"GET":       {"GET", "k"},
	"RPUSH":     {"RPUSH", "k", "a"},
	"LPUSH":     {"LPUSH", "k", "a"},
	"LPOP":      {"LPOP", "k"},
	"LRANGE":    {"LRANGE", "k", "0", "-1"},
	"LLEN":      {"LLEN", "k"},
	"BLPOP":     {"BLPOP", "k", "0"},
	"INCR":      {"INCR", "k"},
	"SADD":      {"SADD", "k", "a"},
	"SISMEMBER": {"SISMEMBER", "k", "a"},
	"SREM":      {"SREM", "k", "a"},
	"SMEMBERS":  {"SMEMBERS", "k"},
	"SCARD":     {"SCARD", "k"},
	"ZADD":      {"ZADD", "k", "1", "a"},
	"ZSCORE":    {"ZSCORE", "k", "a"},
	"ZCARD":     {"ZCARD", "k"},
}

type wrongArityCase struct {
	args []string
	// queue is true when the table's arity rejects the call at MULTI queue
	// time. A false case is a handler-owned upper bound of an optional
	// argument: it queues and fails when EXEC runs it.
	queue bool
}

// wrongArityCalls covers too few arguments for every command, plus too many for
// the exact-arity commands, plus the handler-owned upper bounds.
var wrongArityCalls = map[string][]wrongArityCase{
	"PING":   {{[]string{"PING", "a", "b"}, false}},
	"ECHO":   {{[]string{"ECHO"}, true}, {[]string{"ECHO", "a", "b"}, true}},
	"SET":    {{[]string{"SET"}, true}, {[]string{"SET", "k"}, true}},
	"GET":    {{[]string{"GET"}, true}, {[]string{"GET", "a", "b"}, true}},
	"RPUSH":  {{[]string{"RPUSH"}, true}, {[]string{"RPUSH", "k"}, true}},
	"LPUSH":  {{[]string{"LPUSH"}, true}, {[]string{"LPUSH", "k"}, true}},
	"LPOP":   {{[]string{"LPOP"}, true}, {[]string{"LPOP", "k", "1", "x"}, false}},
	"LRANGE": {{[]string{"LRANGE"}, true}, {[]string{"LRANGE", "k", "0"}, true}, {[]string{"LRANGE", "k", "0", "1", "x"}, true}},
	"LLEN":   {{[]string{"LLEN"}, true}, {[]string{"LLEN", "a", "b"}, true}},
	"BLPOP":  {{[]string{"BLPOP"}, true}, {[]string{"BLPOP", "k"}, true}},
	"INCR":   {{[]string{"INCR"}, true}, {[]string{"INCR", "a", "b"}, true}},
	"SADD":   {{[]string{"SADD"}, true}, {[]string{"SADD", "k"}, true}},
	"SISMEMBER": {
		{[]string{"SISMEMBER"}, true},
		{[]string{"SISMEMBER", "k"}, true},
		{[]string{"SISMEMBER", "k", "a", "b"}, true},
	},
	"SREM": {{[]string{"SREM"}, true}, {[]string{"SREM", "k"}, true}},
	"SMEMBERS": {
		{[]string{"SMEMBERS"}, true},
		{[]string{"SMEMBERS", "k", "x"}, true},
	},
	"SCARD": {
		{[]string{"SCARD"}, true},
		{[]string{"SCARD", "k", "x"}, true},
	},
	"ZADD": {
		{[]string{"ZADD"}, true},
		{[]string{"ZADD", "k"}, true},
		{[]string{"ZADD", "k", "1"}, true},
	},
	"ZSCORE": {
		{[]string{"ZSCORE", "k"}, true},
		{[]string{"ZSCORE", "k", "x", "a"}, true},
	},
	"ZCARD": {
		{[]string{"ZCARD"}, true},
		{[]string{"ZCARD", "k", "a"}, true},
	},
}

// wantArityError formats the client-visible message independently of the
// helper both paths share, so the exact wire text stays pinned.
func wantArityError(name string) RESPValue {
	return ErrorValue(fmt.Sprintf(
		"ERR wrong number of arguments for '%s' command",
		strings.ToLower(name),
	))
}

func wantUnknownCommand(args []string) RESPValue {
	return ErrorValue(fmt.Sprintf("ERR unknown command '%s'", args[0]))
}

// The table, the executor, and MULTI queue validation must be one registry:
// every table entry dispatches, the table holds every dispatched command, and
// valid calls pass both paths.
func TestCommandTableMatchesExecutor(t *testing.T) {
	if len(commandTable) != len(everyCommand) {
		t.Fatalf("commandTable has %d entries, want %d", len(commandTable), len(everyCommand))
	}

	for key, entry := range commandTable {
		if entry.run == nil {
			t.Fatalf("commandTable[%q] has no handler", key)
		}
	}

	for _, name := range everyCommand {
		if _, ok := commandTable[name]; !ok {
			t.Fatalf("%s is missing from commandTable", name)
		}
		args, ok := validCall[name]
		if !ok {
			t.Fatalf("%s has no valid call in the test table", name)
		}
		if reply, queued := checkCommand(args); !queued {
			t.Fatalf("%v: checkCommand rejected a valid call: %+v", args, reply)
		}
		if reply := executeCommand(NewStore(), args, false).Response; reflect.DeepEqual(reply, wantUnknownCommand(args)) {
			t.Fatalf("%v: executeCommand did not dispatch it", args)
		}
	}
}

func TestCommandTableRejectsWrongArity(t *testing.T) {
	for _, name := range everyCommand {
		want := wantArityError(name)
		calls := wrongArityCalls[name]
		if len(calls) == 0 {
			t.Fatalf("%s has no wrong-arity call in the test table", name)
		}

		for _, call := range calls {
			if got := executeCommand(NewStore(), call.args, false).Response; !reflect.DeepEqual(got, want) {
				t.Fatalf("%v: executeCommand = %+v, want %+v", call.args, got, want)
			}

			got, queued := checkCommand(call.args)
			if !call.queue {
				if !queued || !reflect.DeepEqual(got, Simple("QUEUED")) {
					t.Fatalf("%v: checkCommand = %+v, %v; want QUEUED", call.args, got, queued)
				}
				continue
			}
			if queued || !reflect.DeepEqual(got, want) {
				t.Fatalf("%v: checkCommand = %+v, %v; want %+v", call.args, got, queued, want)
			}
		}
	}
}

// The five transaction verbs stay in the session state machine.
func TestTransactionVerbsAreNotTableEntries(t *testing.T) {
	for _, name := range transactionVerbs {
		if _, ok := commandTable[name]; ok {
			t.Fatalf("%s must stay in Session.ProcessCommand, not commandTable", name)
		}
	}
}

// A table arity violation caught while queueing still aborts the transaction.
func TestTableQueueValidationAbortsExec(t *testing.T) {
	for _, name := range everyCommand {
		want := wantArityError(name)
		for _, call := range wrongArityCalls[name] {
			if !call.queue {
				continue
			}
			sess := NewSession(newTestServer(t))
			if got := sess.ProcessCommand([]string{"MULTI"}); !reflect.DeepEqual(got, Simple("OK")) {
				t.Fatalf("%v: MULTI = %+v", call.args, got)
			}
			if got := sess.ProcessCommand(call.args); !reflect.DeepEqual(got, want) {
				t.Fatalf("%v: queue-time validation = %+v, want %+v", call.args, got, want)
			}
			abort := ErrorValue("EXECABORT Transaction discarded because of previous errors.")
			if got := sess.ProcessCommand([]string{"EXEC"}); !reflect.DeepEqual(got, abort) {
				t.Fatalf("%v: EXEC = %+v, want %+v", call.args, got, abort)
			}
		}
	}
}

// A handler-owned upper bound queues, then fills its EXEC slot with the error
// without aborting the rest of the transaction.
func TestHandlerUpperBoundQueuesThenErrorsAtExec(t *testing.T) {
	for _, name := range everyCommand {
		for _, call := range wrongArityCalls[name] {
			if call.queue {
				continue
			}
			sess := NewSession(newTestServer(t))
			sess.ProcessCommand([]string{"MULTI"})
			if got := sess.ProcessCommand(call.args); !reflect.DeepEqual(got, Simple("QUEUED")) {
				t.Fatalf("%v: got %+v, want QUEUED", call.args, got)
			}
			want := ArrayValue(wantArityError(name))
			if got := sess.ProcessCommand([]string{"EXEC"}); !reflect.DeepEqual(got, want) {
				t.Fatalf("%v: EXEC = %+v, want %+v", call.args, got, want)
			}
		}
	}
}
