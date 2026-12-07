package main

import (
	"reflect"
	"testing"
)

// newTestServer starts a real executor for the test and stops it afterwards:
// closing requests ends Run's range loop, so no goroutine outlives the test.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	server := NewServer(NewStore())
	go server.Run()
	t.Cleanup(func() { close(server.requests) })
	return server
}

type sessionStep struct {
	args []string
	want RESPValue
}

func runSessionSteps(t *testing.T, sess *Session, steps []sessionStep) {
	t.Helper()
	for i, st := range steps {
		if got := sess.ProcessCommand(st.args); !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v", i, st.args, got, st.want)
		}
	}
}

func TestSessionTransaction(t *testing.T) {
	sess := NewSession(newTestServer(t))
	runSessionSteps(t, sess, []sessionStep{
		{[]string{"EXEC"}, ErrorValue("ERR EXEC without MULTI")},
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"multi"}, ErrorValue("ERR MULTI calls can not be nested")},
		{[]string{"SET", "a", "1"}, Simple("QUEUED")},
		{[]string{"RPUSH", "l", "x"}, Simple("QUEUED")},
		{[]string{"EXEC"}, ArrayValue(Simple("OK"), IntegerValue(1))},
		{[]string{"EXEC"}, ErrorValue("ERR EXEC without MULTI")},
		{[]string{"GET", "a"}, Bulk("1")},
		// Empty transaction: executeBatch builds a non-nil empty slice, and
		// DeepEqual tells that apart from ArrayValue()'s nil slice.
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"EXEC"}, RESPValue{Type: Array, Array: []RESPValue{}}},
	})
}

func TestSessionQueuedCommandsWaitForExec(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	a.ProcessCommand([]string{"MULTI"})
	a.ProcessCommand([]string{"SET", "k", "v"})
	if got := b.ProcessCommand([]string{"GET", "k"}); !reflect.DeepEqual(got, NullBulk()) {
		t.Fatalf("GET before EXEC = %+v, want null (queued SET ran early)", got)
	}

	a.ProcessCommand([]string{"EXEC"})
	if got := b.ProcessCommand([]string{"GET", "k"}); !reflect.DeepEqual(got, Bulk("v")) {
		t.Fatalf("GET after EXEC = %+v, want \"v\"", got)
	}
}

func TestSessionDiscard(t *testing.T) {
	sess := NewSession(newTestServer(t))
	steps := []struct {
		args []string
		want RESPValue
	}{
		{[]string{"DISCARD"}, ErrorValue("ERR DISCARD without MULTI")},
		{[]string{"SET", "a", "1"}, Simple("OK")},
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "a", "2"}, Simple("QUEUED")},
		{[]string{"discard"}, Simple("OK")},
		{[]string{"GET", "a"}, Bulk("1")},
		{[]string{"EXEC"}, ErrorValue("ERR EXEC without MULTI")},
		{[]string{"DISCARD"}, ErrorValue("ERR DISCARD without MULTI")},
		// A fresh transaction after DISCARD starts with an empty queue.
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"EXEC"}, RESPValue{Type: Array, Array: []RESPValue{}}},
	}
	for i, st := range steps {
		if got := sess.ProcessCommand(st.args); !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v", i, st.args, got, st.want)
		}
	}
}

func TestSessionQueueTimeErrorAbortsExec(t *testing.T) {
	sess := NewSession(newTestServer(t))
	steps := []struct {
		args []string
		want RESPValue
	}{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "a", "1"}, Simple("QUEUED")},
		{[]string{"SET", "b"}, ErrorValue("ERR wrong number of arguments for 'set' command")},
		{[]string{"FLY"}, ErrorValue("ERR unknown command 'FLY'")},
		{[]string{"EXEC"}, ErrorValue("EXECABORT Transaction discarded because of previous errors.")},
		{[]string{"GET", "a"}, NullBulk()},
		// The abort must not leak into the next transaction.
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "a", "2"}, Simple("QUEUED")},
		{[]string{"EXEC"}, ArrayValue(Simple("OK"))},
		// DISCARD clears the flag too.
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"INCR"}, ErrorValue("ERR wrong number of arguments for 'incr' command")},
		{[]string{"DISCARD"}, Simple("OK")},
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"EXEC"}, RESPValue{Type: Array, Array: []RESPValue{}}},
	}
	for i, st := range steps {
		if got := sess.ProcessCommand(st.args); !reflect.DeepEqual(got, st.want) {
			t.Fatalf("step %d %v: got %+v, want %+v", i, st.args, got, st.want)
		}
	}
}
