package main

import (
	"reflect"
	"testing"
	"time"
)

func TestExecuteCommand(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want RESPValue
	}{
		{"empty", nil, ErrorValue("ERR empty command")},
		{"unknown", []string{"FLY"}, ErrorValue("ERR unknown command 'FLY'")},
		{"ping", []string{"PING"}, Simple("PONG")},
		{"ping lowercase", []string{"ping"}, Simple("PONG")},
		{"ping message", []string{"PING", "hi"}, Bulk("hi")},
		{"ping too many", []string{"PING", "a", "b"}, ErrorValue("ERR wrong number of arguments for 'ping' command")},
		{"echo", []string{"ECHO", "hey"}, Bulk("hey")},
		{"echo none", []string{"ECHO"}, ErrorValue("ERR wrong number of arguments for 'echo' command")},
		{"echo too many", []string{"ECHO", "a", "b"}, ErrorValue("ERR wrong number of arguments for 'echo' command")},
		{"get none", []string{"GET"}, ErrorValue("ERR wrong number of arguments for 'get' command")},
		{"get missing", []string{"GET", "nope"}, NullBulk()},
		{"set bad args", []string{"SET", "k"}, ErrorValue("ERR wrong number of arguments for 'set' command")},
		{"set syntax", []string{"SET", "k", "v", "BAD"}, ErrorValue("ERR syntax error")},
		{"rpush no args", []string{"RPUSH"}, ErrorValue("ERR wrong number of arguments for 'rpush' command")},
		{"rpush missing element", []string{"RPUSH", "k"}, ErrorValue("ERR wrong number of arguments for 'rpush' command")},
		{"lrange no args", []string{"LRANGE"}, ErrorValue("ERR wrong number of arguments for 'lrange' command")},
		{"lrange too few", []string{"LRANGE", "k", "0"}, ErrorValue("ERR wrong number of arguments for 'lrange' command")},
		{"lrange too many", []string{"LRANGE", "k", "0", "-1", "extra"}, ErrorValue("ERR wrong number of arguments for 'lrange' command")},
		{"lrange invalid start", []string{"LRANGE", "k", "abc", "-1"}, ErrorValue("ERR value is not an integer or out of range")},
		{"lrange invalid stop", []string{"LRANGE", "k", "0", "abc"}, ErrorValue("ERR value is not an integer or out of range")},
		{"lpush no args", []string{"LPUSH"}, ErrorValue("ERR wrong number of arguments for 'lpush' command")},
		{"lpush missing element", []string{"LPUSH", "k"}, ErrorValue("ERR wrong number of arguments for 'lpush' command")},
		{"llen no args", []string{"LLEN"}, ErrorValue("ERR wrong number of arguments for 'llen' command")},
		{"llen too many", []string{"LLEN", "k", "extra"}, ErrorValue("ERR wrong number of arguments for 'llen' command")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := executeCommand(NewStore(), tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestExecuteSetGetSequence(t *testing.T) {
	s := NewStore()

	steps := []struct {
		args []string
		want RESPValue
	}{
		{[]string{"SET", "k", "v"}, Simple("OK")},
		{[]string{"GET", "k"}, Bulk("v")},
		{[]string{"SET", "k", "v2", "NX"}, NullBulk()},
		{[]string{"GET", "k"}, Bulk("v")},
		{[]string{"SET", "k", "v3", "XX"}, Simple("OK")},
		{[]string{"GET", "k"}, Bulk("v3")},
		{[]string{"SET", "new", "x", "XX"}, NullBulk()},
		{[]string{"GET", "new"}, NullBulk()},
		{[]string{"SET", "new", "x", "NX"}, Simple("OK")},
		{[]string{"GET", "new"}, Bulk("x")},
		{[]string{"SET", "e", "v", "EX", "3600"}, Simple("OK")},
		{[]string{"GET", "e"}, Bulk("v")},
	}

	for i, st := range steps {
		got := executeCommand(s, st.args)
		if !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v", i, st.args, got, st.want)
		}
	}
}

func TestExecuteSetPXExpires(t *testing.T) {
	s := NewStore()

	got := executeCommand(s, []string{"SET", "k", "v", "PX", "20"})
	if !reflect.DeepEqual(got, Simple("OK")) {
		t.Fatalf("SET = %+v", got)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		if reflect.DeepEqual(executeCommand(s, []string{"GET", "k"}), NullBulk()) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("key did not expire within 5s")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestExecuteRPushLRangeSequence(t *testing.T) {
	s := NewStore()

	steps := []struct {
		args []string
		want RESPValue
	}{
		{[]string{"RPUSH", "k", "a", "b", "c"}, IntegerValue(3)},
		{[]string{"LRANGE", "k", "0", "-1"}, ArrayValue(Bulk("a"), Bulk("b"), Bulk("c"))},
		{[]string{"RPUSH", "k", "d"}, IntegerValue(4)},
		{[]string{"LRANGE", "k", "-2", "-1"}, ArrayValue(Bulk("c"), Bulk("d"))},
		{[]string{"LRANGE", "missing", "0", "-1"}, RESPValue{
			Type:  Array,
			Array: []RESPValue{},
		}},
	}

	for i, st := range steps {
		got := executeCommand(s, st.args)
		if !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v", i, st.args, got, st.want)
		}
	}
}

func TestExecuteWrongType(t *testing.T) {
	s := NewStore()

	// Create a string key.
	executeCommand(s, []string{"SET", "string", "value"})

	want := ErrorValue(
		"WRONGTYPE Operation against a key holding the wrong kind of value",
	)

	tests := []struct {
		name string
		args []string
	}{
		{"GET list", []string{"GET", "list"}},
		{"RPUSH string", []string{"RPUSH", "string", "b"}},
		{"LRANGE string", []string{"LRANGE", "string", "0", "-1"}},
	}

	// Create a list key.
	executeCommand(s, []string{"RPUSH", "list", "a"})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := executeCommand(s, tt.args)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}

	// RPUSH on an existing list should append successfully.
	got := executeCommand(s, []string{"RPUSH", "list", "b"})
	if !reflect.DeepEqual(got, IntegerValue(2)) {
		t.Fatalf("RPUSH = %+v, want integer 2", got)
	}

	// LRANGE on an existing list should return its elements.
	got = executeCommand(s, []string{"LRANGE", "list", "0", "-1"})
	expected := ArrayValue(Bulk("a"), Bulk("b"))

	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("LRANGE = %+v, want %+v", got, expected)
	}
}

func TestExecuteSetOverwritesList(t *testing.T) {
	s := NewStore()

	executeCommand(s, []string{"RPUSH", "k", "a", "b"})

	if got := executeCommand(s, []string{"SET", "k", "hello"}); !reflect.DeepEqual(got, Simple("OK")) {
		t.Fatalf("SET = %+v", got)
	}

	if got := executeCommand(s, []string{"GET", "k"}); !reflect.DeepEqual(got, Bulk("hello")) {
		t.Fatalf("GET = %+v", got)
	}

	want := ErrorValue("WRONGTYPE Operation against a key holding the wrong kind of value")
	if got := executeCommand(s, []string{"LRANGE", "k", "0", "-1"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("LRANGE = %+v, want %+v", got, want)
	}
}

func TestExecuteLPushLLenSequence(t *testing.T) {
	s := NewStore()

	steps := []struct {
		args []string
		want RESPValue
	}{
		{[]string{"RPUSH", "k", "a"}, IntegerValue(1)},
		{[]string{"LPUSH", "k", "x", "y"}, IntegerValue(3)},
		{[]string{"LRANGE", "k", "0", "-1"}, ArrayValue(
			Bulk("y"), Bulk("x"), Bulk("a"),
		)},
		{[]string{"LLEN", "k"}, IntegerValue(3)},
		{[]string{"LLEN", "missing"}, IntegerValue(0)},
		{[]string{"LPUSH", "new", "a"}, IntegerValue(1)},
		{[]string{"LLEN", "new"}, IntegerValue(1)},
	}

	for i, st := range steps {
		got := executeCommand(s, st.args)
		if !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v",
				i, st.args, got, st.want)
		}
	}
}
