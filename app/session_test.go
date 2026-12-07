package main

import (
	"bytes"
	"reflect"
	"testing"
	"time"
)

// newTestServer starts a real executor for the test and stops it afterwards:
// closing requests ends Run's range loop, so no goroutine outlives the test.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	return newTestServerWithClock(t, time.Now)
}

// newTestServerWithClock starts a real executor over a store driven by now, so
// tests can advance expiry deterministically.
func newTestServerWithClock(t *testing.T, now func() time.Time) *Server {
	t.Helper()
	server := NewServer(newStoreWithClock(now))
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

// TestSessionBLPopWaitedReplyMatchesImmediate pins that a reply produced after
// waiting on a registered waiter is byte-identical to the immediate path.
func TestSessionBLPopWaitedReplyMatchesImmediate(t *testing.T) {
	server := newTestServer(t)
	sess := NewSession(server)

	if got := sess.ProcessCommand([]string{"RPUSH", "q", "v"}); !reflect.DeepEqual(got, IntegerValue(1)) {
		t.Fatalf("RPUSH = %+v, want 1", got)
	}
	immediate := sess.ProcessCommand([]string{"BLPOP", "q", "0"})

	// Register a waiter through the executor, serve it from another command,
	// then resolve it the way the connection goroutine does.
	pending := server.Submit([]string{"BLPOP", "q", "0"})
	if pending.Waiter == nil {
		t.Fatal("BLPOP on an empty list returned no waiter")
	}
	if got := server.Submit([]string{"RPUSH", "q", "v"}); !reflect.DeepEqual(got.Response, IntegerValue(1)) {
		t.Fatalf("RPUSH serving the waiter = %+v, want 1", got.Response)
	}
	waited := pending.Await(server.store)

	if want := ArrayValue(Bulk("q"), Bulk("v")); !reflect.DeepEqual(waited, want) {
		t.Fatalf("waited BLPOP reply = %+v, want %+v", waited, want)
	}

	var immediateWire, waitedWire bytes.Buffer
	writeRESP(&immediateWire, immediate)
	writeRESP(&waitedWire, waited)
	if got, want := waitedWire.String(), immediateWire.String(); got != want {
		t.Fatalf("waited BLPOP wire = %q, immediate = %q", got, want)
	}
}

// TestSessionBLPopTimeoutFollowsStoreClock pins that a BLPOP timeout is a
// duration on the store clock: it must not time out early when the store clock
// lags wall time, nor stretch when it runs ahead.
func TestSessionBLPopTimeoutFollowsStoreClock(t *testing.T) {
	t.Run("store clock behind wall time", func(t *testing.T) {
		clock := newFakeClock()
		server := newTestServerWithClock(t, clock.Now)

		pending := server.Submit([]string{"BLPOP", "q", "0.05"})
		if pending.Waiter == nil {
			t.Fatal("BLPOP on an empty list returned no waiter")
		}
		start := time.Now()
		if got := pending.Await(server.store); !reflect.DeepEqual(got, NullArrayValue()) {
			t.Fatalf("timed-out BLPOP = %+v, want a null array", got)
		}
		if elapsed := time.Since(start); elapsed < 25*time.Millisecond {
			t.Fatalf("BLPOP with a 50ms timeout returned after %v before the clock advanced", elapsed)
		}
	})

	t.Run("store clock ahead of wall time", func(t *testing.T) {
		clock := newFakeClock()
		clock.Advance(time.Since(clock.Now()) + time.Hour)
		server := newTestServerWithClock(t, clock.Now)

		pending := server.Submit([]string{"BLPOP", "q", "0.05"})
		if pending.Waiter == nil {
			t.Fatal("BLPOP on an empty list returned no waiter")
		}
		done := make(chan RESPValue, 1)
		go func() { done <- pending.Await(server.store) }()
		select {
		case got := <-done:
			if !reflect.DeepEqual(got, NullArrayValue()) {
				t.Fatalf("timed-out BLPOP = %+v, want a null array", got)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("BLPOP with a 50ms timeout still blocked after 2s; the clock offset stretched it")
		}
	})
}

// TestSessionBLPopWaitedTimeout pins that a waited result still honors its
// deadline and leaves no waiter behind.
func TestSessionBLPopWaitedTimeout(t *testing.T) {
	server := newTestServer(t)

	pending := server.Submit([]string{"BLPOP", "q", "0.05"})
	if pending.Waiter == nil {
		t.Fatal("BLPOP on an empty list returned no waiter")
	}
	start := time.Now()
	if got := pending.Await(server.store); !reflect.DeepEqual(got, NullArrayValue()) {
		t.Fatalf("timed-out BLPOP = %+v, want a null array", got)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("BLPOP waited %v, want about 50ms", elapsed)
	}

	// The cancelled waiter must not consume the next push.
	if got := server.Submit([]string{"RPUSH", "q", "v"}); !reflect.DeepEqual(got.Response, IntegerValue(1)) {
		t.Fatalf("RPUSH after timeout = %+v, want 1", got.Response)
	}
	if got := server.Execute([]string{"BLPOP", "q", "0"}); !reflect.DeepEqual(got, ArrayValue(Bulk("q"), Bulk("v"))) {
		t.Fatalf("BLPOP after timeout = %+v, want q v", got)
	}
}
