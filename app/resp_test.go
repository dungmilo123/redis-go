package main

import (
	"bufio"
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestReadCommand(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    []string
		wantErr bool
	}{
		{"ping", "*1\r\n$4\r\nPING\r\n", []string{"PING"}, false},
		{"echo", "*2\r\n$4\r\nECHO\r\n$3\r\nhey\r\n", []string{"ECHO", "hey"}, false},
		{"empty array", "*0\r\n", []string{}, false},
		{"empty bulk", "*1\r\n$0\r\n\r\n", []string{""}, false},
		{"bulk containing CRLF", "*1\r\n$4\r\na\r\nb\r\n", []string{"a\r\nb"}, false},
		{"not an array", "+OK\r\n", nil, true},
		{"empty header line", "\r\n", nil, true},
		{"bad count", "*x\r\n", nil, true},
		{"negative count", "*-1\r\n", nil, true},
		{"count too large", "*10001\r\n", nil, true},
		{"item not bulk", "*1\r\n:5\r\n", nil, true},
		{"bad bulk length", "*1\r\n$x\r\n", nil, true},
		{"negative bulk length", "*1\r\n$-1\r\n", nil, true},
		{"bulk too large", "*1\r\n$1000001\r\n", nil, true},
		{"truncated data", "*1\r\n$5\r\nab", nil, true},
		{"missing terminator", "*1\r\n$2\r\nabXY", nil, true},
		{"header without CRLF", "*1\n", nil, true},
		{"missing items", "*2\r\n$4\r\nPING\r\n", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := readCommand(bufio.NewReader(strings.NewReader(tt.in)))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReadCommandPipelined(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("*1\r\n$4\r\nPING\r\n*2\r\n$4\r\nECHO\r\n$1\r\nx\r\n"))
	first, err := readCommand(r)
	if err != nil || !reflect.DeepEqual(first, []string{"PING"}) {
		t.Fatalf("first = %q, %v", first, err)
	}
	second, err := readCommand(r)
	if err != nil || !reflect.DeepEqual(second, []string{"ECHO", "x"}) {
		t.Fatalf("second = %q, %v", second, err)
	}
}

func TestWriteRESP(t *testing.T) {
	tests := []struct {
		name    string
		in      RESPValue
		want    string
		wantErr bool
	}{
		{"simple", Simple("OK"), "+OK\r\n", false},
		{"error", ErrorValue("ERR boom"), "-ERR boom\r\n", false},
		{"integer", IntegerValue(42), ":42\r\n", false},
		{"negative integer", IntegerValue(-7), ":-7\r\n", false},
		{"bulk", Bulk("hello"), "$5\r\nhello\r\n", false},
		{"empty bulk", Bulk(""), "$0\r\n\r\n", false},
		{"bulk with CRLF", Bulk("a\r\nb"), "$4\r\na\r\nb\r\n", false},
		{"null bulk", NullBulk(), "$-1\r\n", false},
		{"empty array", ArrayValue(), "*0\r\n", false},
		{"nested array", ArrayValue(Bulk("a"), IntegerValue(1), ArrayValue(Simple("x"))), "*3\r\n$1\r\na\r\n:1\r\n*1\r\n+x\r\n", false},
		{"simple with LF", Simple("a\nb"), "", true},
		{"error with CR", ErrorValue("a\rb"), "", true},
		{"unknown type", RESPValue{Type: ValueType(99)}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := writeRESP(&buf, tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && buf.String() != tt.want {
				t.Fatalf("got %q, want %q", buf.String(), tt.want)
			}
		})
	}
}
