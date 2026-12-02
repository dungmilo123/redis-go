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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := executeCommand(NewStore(), tt.args); !reflect.DeepEqual(got, tt.want) {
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
		if got := executeCommand(s, st.args); !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v", i, st.args, got, st.want)
		}
	}
}

func TestExecuteSetPXExpires(t *testing.T) {
	s := NewStore()
	if got := executeCommand(s, []string{"SET", "k", "v", "PX", "20"}); !reflect.DeepEqual(got, Simple("OK")) {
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
