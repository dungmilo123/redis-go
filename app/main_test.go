package main

import (
	"bufio"
	"bytes"
	"errors"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestAcceptErrorLoggerThrottles(t *testing.T) {
	var out bytes.Buffer
	now := time.Unix(1700000000, 0)
	logger := &acceptErrorLogger{w: &out, now: func() time.Time { return now }}

	first := "Error accepting connection: accept: too many open files\n"
	logger.log(errors.New("accept: too many open files"))
	if got := out.String(); got != first {
		t.Fatalf("first diagnostic = %q, want %q", got, first)
	}

	for range 3 {
		logger.log(errors.New("accept: too many open files"))
	}
	if got := out.String(); got != first {
		t.Fatalf("diagnostics within one second = %q, want only the first", got)
	}

	now = now.Add(time.Second)
	logger.log(errors.New("accept: too many open files"))
	want := first + "Error accepting connection: accept: too many open files (3 similar errors suppressed)\n"
	if got := out.String(); got != want {
		t.Fatalf("diagnostics after one second = %q, want %q", got, want)
	}
}

type errorListener struct {
	stop  chan struct{}
	calls atomic.Int64
}

func (l *errorListener) Accept() (net.Conn, error) {
	l.calls.Add(1)
	select {
	case <-l.stop:
		return nil, net.ErrClosed
	default:
		return nil, errors.New("accept: too many open files")
	}
}

func (l *errorListener) Close() error   { return nil }
func (l *errorListener) Addr() net.Addr { return &net.TCPAddr{} }

// A persistent accept failure must not spin the accept loop or flood the log.
func TestServeBacksOffAndThrottlesAcceptErrors(t *testing.T) {
	ln := &errorListener{stop: make(chan struct{})}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdout := os.Stdout
	os.Stdout = w

	served := make(chan struct{})
	go func() {
		serve(ln, NewServer(NewStore()))
		close(served)
	}()

	lines := make(chan int, 1)
	go func() {
		scanner := bufio.NewScanner(r)
		n := 0
		for scanner.Scan() {
			n++
		}
		lines <- n
	}()

	time.Sleep(150 * time.Millisecond)
	close(ln.stop)
	<-served
	os.Stdout = oldStdout
	w.Close()

	if got := <-lines; got != 1 {
		t.Fatalf("diagnostics in 150ms of failed accepts = %d lines, want 1", got)
	}
	if calls := ln.calls.Load(); calls >= 1000 {
		t.Fatalf("accept attempts in 150ms = %d, want a retry backoff", calls)
	}
}
