package main

import (
	"reflect"
	"sort"
	"testing"
	"time"
)

func TestRun(t *testing.T) {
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
		{"incr no args", []string{"INCR"}, ErrorValue("ERR wrong number of arguments for 'incr' command")},
		{"incr too many args", []string{"INCR", "k", "extra"}, ErrorValue("ERR wrong number of arguments for 'incr' command")},
		{"incr lowercase", []string{"incr", "k"}, IntegerValue(1)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run(NewStore(), tt.args)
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
		got := run(s, st.args)
		if !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v", i, st.args, got, st.want)
		}
	}
}

func TestExecuteSetPXExpires(t *testing.T) {
	clock := newFakeClock()
	s := newStoreWithClock(clock.Now)

	got := run(s, []string{"SET", "k", "v", "PX", "20"})
	if !reflect.DeepEqual(got, Simple("OK")) {
		t.Fatalf("SET = %+v", got)
	}

	if got := run(s, []string{"GET", "k"}); !reflect.DeepEqual(got, Bulk("v")) {
		t.Fatalf("GET before TTL = %+v, want v", got)
	}

	clock.Advance(21 * time.Millisecond)

	if got := run(s, []string{"GET", "k"}); !reflect.DeepEqual(got, NullBulk()) {
		t.Fatalf("GET past TTL = %+v, want null", got)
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
		got := run(s, st.args)
		if !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v", i, st.args, got, st.want)
		}
	}
}

func TestExecuteSetSequence(t *testing.T) {
	s := NewStore()

	steps := []struct {
		args []string
		want RESPValue
	}{
		{[]string{"SADD", "k", "a", "b", "a"}, IntegerValue(2)},
		{[]string{"SISMEMBER", "k", "a"}, IntegerValue(1)},
		{[]string{"SISMEMBER", "k", "z"}, IntegerValue(0)},
		{[]string{"SISMEMBER", "missing", "a"}, IntegerValue(0)},
		{[]string{"SADD", "k", "b", "c"}, IntegerValue(1)},
		{[]string{"SREM", "k", "b", "z"}, IntegerValue(1)},
		{[]string{"SISMEMBER", "k", "b"}, IntegerValue(0)},
		{[]string{"SREM", "k", "a", "c"}, IntegerValue(2)},
		{[]string{"SISMEMBER", "k", "a"}, IntegerValue(0)},
	}

	for i, st := range steps {
		got := run(s, st.args)
		if !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v", i, st.args, got, st.want)
		}
	}
}

// setMembers normalizes an SMEMBERS reply: set iteration order is unspecified,
// so the reply is read as a sorted bulk-string slice.
func setMembers(t *testing.T, reply RESPValue) []string {
	t.Helper()
	if reply.Type != Array {
		t.Fatalf("SMEMBERS reply type = %v, want array", reply.Type)
	}

	members := make([]string, len(reply.Array))
	for i, item := range reply.Array {
		if item.Type != BulkString {
			t.Fatalf("SMEMBERS item = %+v, want bulk string", item)
		}
		members[i] = item.Str
	}
	sort.Strings(members)

	return members
}

func TestExecuteSetReadSequence(t *testing.T) {
	s := NewStore()

	steps := []struct {
		args []string
		want RESPValue
	}{
		{[]string{"SADD", "k", "a", "b", "c"}, IntegerValue(3)},
		{[]string{"SCARD", "k"}, IntegerValue(3)},
		{[]string{"SCARD", "missing"}, IntegerValue(0)},
	}

	for i, st := range steps {
		got := run(s, st.args)
		if !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v", i, st.args, got, st.want)
		}
	}

	if got := setMembers(t, run(s, []string{"SMEMBERS", "k"})); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("SMEMBERS = %v, want [a b c]", got)
	}
	if got := setMembers(t, run(s, []string{"SMEMBERS", "missing"})); len(got) != 0 {
		t.Fatalf("SMEMBERS on missing key = %v, want empty", got)
	}

	run(s, []string{"SREM", "k", "b"})

	if got := run(s, []string{"SCARD", "k"}); !reflect.DeepEqual(got, IntegerValue(2)) {
		t.Fatalf("SCARD after SREM = %+v, want 2", got)
	}
	if got := setMembers(t, run(s, []string{"SMEMBERS", "k"})); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatalf("SMEMBERS after SREM = %v, want [a c]", got)
	}
}

func TestExecuteSetWrongType(t *testing.T) {
	s := NewStore()
	want := ErrorValue("WRONGTYPE Operation against a key holding the wrong kind of value")

	run(s, []string{"SET", "string", "value"})

	for _, args := range [][]string{
		{"SADD", "string", "a"},
		{"SISMEMBER", "string", "a"},
		{"SREM", "string", "a"},
		{"SMEMBERS", "string"},
		{"SCARD", "string"},
	} {
		if got := run(s, args); !reflect.DeepEqual(got, want) {
			t.Fatalf("%v: got %+v, want %+v", args, got, want)
		}
	}

	run(s, []string{"SADD", "set", "a"})
	for _, args := range [][]string{
		{"GET", "set"},
		{"LPUSH", "set", "x"},
	} {
		if got := run(s, args); !reflect.DeepEqual(got, want) {
			t.Fatalf("%v: got %+v, want %+v", args, got, want)
		}
	}
}

func TestExecuteWrongType(t *testing.T) {
	s := NewStore()

	// Create a string key.
	run(s, []string{"SET", "string", "value"})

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
	run(s, []string{"RPUSH", "list", "a"})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run(s, tt.args)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}

	// RPUSH on an existing list should append successfully.
	got := run(s, []string{"RPUSH", "list", "b"})
	if !reflect.DeepEqual(got, IntegerValue(2)) {
		t.Fatalf("RPUSH = %+v, want integer 2", got)
	}

	// LRANGE on an existing list should return its elements.
	got = run(s, []string{"LRANGE", "list", "0", "-1"})
	expected := ArrayValue(Bulk("a"), Bulk("b"))

	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("LRANGE = %+v, want %+v", got, expected)
	}
}

func TestExecuteSetOverwritesList(t *testing.T) {
	s := NewStore()

	run(s, []string{"RPUSH", "k", "a", "b"})

	if got := run(s, []string{"SET", "k", "hello"}); !reflect.DeepEqual(got, Simple("OK")) {
		t.Fatalf("SET = %+v", got)
	}

	if got := run(s, []string{"GET", "k"}); !reflect.DeepEqual(got, Bulk("hello")) {
		t.Fatalf("GET = %+v", got)
	}

	want := ErrorValue("WRONGTYPE Operation against a key holding the wrong kind of value")
	if got := run(s, []string{"LRANGE", "k", "0", "-1"}); !reflect.DeepEqual(got, want) {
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
		got := run(s, st.args)
		if !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v",
				i, st.args, got, st.want)
		}
	}
}

func TestExecuteIncrSequence(t *testing.T) {
	s := NewStore()

	steps := []struct {
		args []string
		want RESPValue
	}{
		{[]string{"INCR", "counter"}, IntegerValue(1)},
		{[]string{"GET", "counter"}, Bulk("1")},
		{[]string{"INCR", "counter"}, IntegerValue(2)},
		{[]string{"INCR", "counter"}, IntegerValue(3)},
		{[]string{"GET", "counter"}, Bulk("3")},

		// INCR should work with an existing integer value.
		{[]string{"SET", "counter", "41"}, Simple("OK")},
		{[]string{"INCR", "counter"}, IntegerValue(42)},
		{[]string{"GET", "counter"}, Bulk("42")},

		// Negative values are valid integers.
		{[]string{"SET", "negative", "-10"}, Simple("OK")},
		{[]string{"INCR", "negative"}, IntegerValue(-9)},
		{[]string{"GET", "negative"}, Bulk("-9")},
	}

	for i, step := range steps {
		got := run(s, step.args)
		if !reflect.DeepEqual(got, step.want) {
			t.Fatalf(
				"step %d %v: got %+v, want %+v",
				i, step.args, got, step.want,
			)
		}
	}
}

func TestExecuteIncrInvalidValue(t *testing.T) {
	tests := []struct {
		name  string
		value string
	}{
		{"alphabetic", "hello"},
		{"decimal", "1.5"},
		{"empty", ""},
		{"positive overflow", "9223372036854775808"},
		{"negative overflow", "-9223372036854775809"},
	}

	want := ErrorValue("ERR value is not an integer or out of range")

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewStore()

			run(s, []string{"SET", "counter", tt.value})

			got := run(s, []string{"INCR", "counter"})
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("INCR = %+v, want %+v", got, want)
			}

			// Failed INCR must leave the original value untouched.
			got = run(s, []string{"GET", "counter"})
			expected := Bulk(tt.value)

			if !reflect.DeepEqual(got, expected) {
				t.Fatalf("GET after failed INCR = %+v, want %+v",
					got, expected)
			}
		})
	}
}

func TestExecuteIncrOverflow(t *testing.T) {
	s := NewStore()

	run(s, []string{
		"SET", "counter", "9223372036854775807",
	})

	want := ErrorValue("ERR value is not an integer or out of range")

	got := run(s, []string{"INCR", "counter"})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("INCR = %+v, want %+v", got, want)
	}

	// Overflow must not modify the stored value.
	got = run(s, []string{"GET", "counter"})
	expected := Bulk("9223372036854775807")

	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("GET after overflow = %+v, want %+v", got, expected)
	}
}

func TestExecuteIncrWrongType(t *testing.T) {
	s := NewStore()

	run(s, []string{"RPUSH", "list", "a", "b"})

	want := ErrorValue(
		"WRONGTYPE Operation against a key holding the wrong kind of value",
	)

	got := run(s, []string{"INCR", "list"})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("INCR = %+v, want %+v", got, want)
	}
}

// run executes one command and returns just its reply
func run(s *Store, args []string) RESPValue {
	return executeCommand(s, args, false).Response
}
