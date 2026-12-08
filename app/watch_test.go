package main

import (
	"testing"
	"time"
)

type wireStep struct {
	c    *client
	args []string
	want string
}

func TestSessionWatchRunsWhenKeyUnchanged(t *testing.T) {
	server := newTestServer(t)
	a := NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "k"}, Simple("OK")},
		// The transaction's own writes do not invalidate its WATCH.
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "k", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, ArrayValue(Simple("OK"))},
		{[]string{"GET", "k"}, Bulk("1")},
	})
}

func TestSessionWatchAbortsOnOtherClientWrite(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "k"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"SET", "k", "2"}, Simple("OK")},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		// A CAS conflict is a null array, not an error.
		{[]string{"EXEC"}, NullArrayValue()},
		{[]string{"GET", "x"}, NullBulk()},
	})
}

func TestSessionWatchAbortsOnSameClientWrite(t *testing.T) {
	server := newTestServer(t)
	a := NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "k"}, Simple("OK")},
		{[]string{"SET", "k", "2"}, Simple("OK")},
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, NullArrayValue()},
	})
}

func TestSessionWatchAbortsOnSameValueRewrite(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"SET", "k", "v"}, Simple("OK")},
		{[]string{"WATCH", "k"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"SET", "k", "v"}, Simple("OK")},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, NullArrayValue()},
	})
}

func TestSessionWatchAbortsOnListWrite(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "list"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"LPUSH", "list", "v"}, IntegerValue(1)},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, NullArrayValue()},
	})
}

func TestSessionWatchAbortsOnSetWrite(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "set"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"SADD", "set", "a"}, IntegerValue(1)},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, NullArrayValue()},
	})
}

func TestSessionWatchIgnoresNoopSetWrites(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, b, []sessionStep{
		{[]string{"SADD", "set", "a"}, IntegerValue(1)},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "set"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		// A duplicate SADD and a SREM of an absent member change nothing, so
		// the watcher's EXEC still runs.
		{[]string{"SADD", "set", "a"}, IntegerValue(0)},
		{[]string{"SREM", "set", "z"}, IntegerValue(0)},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, ArrayValue(Simple("OK"))},
	})
}

func TestSessionWatchAccumulates(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "a"}, Simple("OK")},
		{[]string{"WATCH", "b"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"SET", "b", "2"}, Simple("OK")},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, NullArrayValue()},
	})
}

func TestSessionRewatchKeepsOriginalVersion(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "k"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"SET", "k", "2"}, Simple("OK")},
	})
	// Watching the same key again must not refresh its snapshot.
	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "k"}, Simple("OK")},
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, NullArrayValue()},
	})
}

func TestSessionWatchIgnoresUnrelatedWrites(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "k"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"SET", "other", "2"}, Simple("OK")},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, ArrayValue(Simple("OK"))},
		{[]string{"GET", "x"}, Bulk("1")},
	})
}

func TestSessionUnwatchClearsWatch(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "k"}, Simple("OK")},
		{[]string{"UNWATCH"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"SET", "k", "2"}, Simple("OK")},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, ArrayValue(Simple("OK"))},
	})
}

func TestSessionExecClearsWatch(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "k"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"SET", "k", "2"}, Simple("OK")},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"EXEC"}, NullArrayValue()},
		// The failed EXEC unwatched k, so this transaction runs.
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, ArrayValue(Simple("OK"))},
		{[]string{"GET", "x"}, Bulk("1")},
	})
}

func TestSessionDiscardClearsWatch(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "k"}, Simple("OK")},
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"DISCARD"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"SET", "k", "2"}, Simple("OK")},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, ArrayValue(Simple("OK"))},
	})
}

func TestSessionWatchInsideMultiIsAnError(t *testing.T) {
	server := newTestServer(t)
	a := NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"WATCH", "k"}, ErrorValue("ERR WATCH inside MULTI is not allowed")},
		// The error must not make the transaction dirty.
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, ArrayValue(Simple("OK"))},
		{[]string{"GET", "x"}, Bulk("1")},
	})
}

func TestSessionWatchArity(t *testing.T) {
	server := newTestServer(t)
	a := NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH"}, ErrorValue("ERR wrong number of arguments for 'watch' command")},
		{[]string{"UNWATCH", "k"}, ErrorValue("ERR wrong number of arguments for 'unwatch' command")},
	})
}

func TestSessionExecAbortBeatsWatchConflict(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "k"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"SET", "k", "2"}, Simple("OK")},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET"}, ErrorValue("ERR wrong number of arguments for 'set' command")},
		{[]string{"EXEC"}, ErrorValue("EXECABORT Transaction discarded because of previous errors.")},
	})
}

func TestSessionWatchAbortsWhenKeyExpires(t *testing.T) {
	clock := newFakeClock()
	server := newTestServerWithClock(t, clock.Now)
	a := NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"SET", "k", "v", "PX", "50"}, Simple("OK")},
		{[]string{"WATCH", "k"}, Simple("OK")},
	})
	clock.Advance(51 * time.Millisecond)
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, NullArrayValue()},
		{[]string{"GET", "x"}, NullBulk()},
	})
}

func TestSessionWatchIgnoresExpiryBeforeWatch(t *testing.T) {
	clock := newFakeClock()
	server := newTestServerWithClock(t, clock.Now)
	sess := NewSession(server)

	runSessionSteps(t, sess, []sessionStep{
		{[]string{"SET", "k", "v", "PX", "50"}, Simple("OK")},
	})
	clock.Advance(51 * time.Millisecond)
	// The key was already dead when WATCH ran, so nothing changed after the watch.
	runSessionSteps(t, sess, []sessionStep{
		{[]string{"WATCH", "k"}, Simple("OK")},
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, ArrayValue(Simple("OK"))},
		{[]string{"GET", "x"}, Bulk("1")},
	})
}

func TestSessionWatchMultipleKeysInOneCall(t *testing.T) {
	server := newTestServer(t)
	a, b := NewSession(server), NewSession(server)

	runSessionSteps(t, a, []sessionStep{
		{[]string{"WATCH", "a", "b"}, Simple("OK")},
	})
	runSessionSteps(t, b, []sessionStep{
		{[]string{"SET", "b", "2"}, Simple("OK")},
	})
	runSessionSteps(t, a, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"SET", "x", "1"}, Simple("QUEUED")},
		{[]string{"EXEC"}, NullArrayValue()},
	})
}

func TestIntegrationWatchConflict(t *testing.T) {
	addr := startServer(t)
	a, b := dial(t, addr), dial(t, addr)

	steps := []wireStep{
		{a, []string{"WATCH", "k"}, "+OK\r\n"},
		{b, []string{"SET", "k", "2"}, "+OK\r\n"},
		{a, []string{"MULTI"}, "+OK\r\n"},
		{a, []string{"SET", "x", "1"}, "+QUEUED\r\n"},
		{a, []string{"EXEC"}, "*-1\r\n"},
		{a, []string{"GET", "x"}, "$-1\r\n"},
	}
	for i, st := range steps {
		if got := st.c.cmd(st.args...); got != st.want {
			t.Fatalf("step %d %v: got %q, want %q", i, st.args, got, st.want)
		}
	}
}

func TestIntegrationWatchExpiry(t *testing.T) {
	clock := newFakeClock()
	addr := startServerWithClock(t, clock.Now)
	c := dial(t, addr)

	before := []wireStep{
		{c, []string{"SET", "k", "v", "PX", "50"}, "+OK\r\n"},
		{c, []string{"WATCH", "k"}, "+OK\r\n"},
	}
	for i, st := range before {
		if got := st.c.cmd(st.args...); got != st.want {
			t.Fatalf("step %d %v: got %q, want %q", i, st.args, got, st.want)
		}
	}

	clock.Advance(51 * time.Millisecond)

	after := []wireStep{
		{c, []string{"MULTI"}, "+OK\r\n"},
		{c, []string{"SET", "x", "1"}, "+QUEUED\r\n"},
		{c, []string{"EXEC"}, "*-1\r\n"},
		{c, []string{"GET", "x"}, "$-1\r\n"},
	}
	for i, st := range after {
		if got := st.c.cmd(st.args...); got != st.want {
			t.Fatalf("after expiry step %d %v: got %q, want %q", i, st.args, got, st.want)
		}
	}
}
