package main

import (
	"testing"
	"time"
)

func TestParseSetArgs(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		key     string
		value   string
		opts    SetOptions
		wantErr string
	}{
		{"plain", []string{"k", "v"}, "k", "v", SetOptions{}, ""},
		{"EX", []string{"k", "v", "EX", "10"}, "k", "v", SetOptions{Expiration: 10 * time.Second}, ""},
		{"PX", []string{"k", "v", "PX", "250"}, "k", "v", SetOptions{Expiration: 250 * time.Millisecond}, ""},
		{"lowercase px", []string{"k", "v", "px", "5"}, "k", "v", SetOptions{Expiration: 5 * time.Millisecond}, ""},
		{"NX", []string{"k", "v", "NX"}, "k", "v", SetOptions{NX: true}, ""},
		{"XX", []string{"k", "v", "xx"}, "k", "v", SetOptions{XX: true}, ""},
		{"NX with PX", []string{"k", "v", "NX", "PX", "100"}, "k", "v", SetOptions{NX: true, Expiration: 100 * time.Millisecond}, ""},
		{"PX before XX", []string{"k", "v", "PX", "100", "XX"}, "k", "v", SetOptions{XX: true, Expiration: 100 * time.Millisecond}, ""},
		{"too few args", []string{"k"}, "", "", SetOptions{}, "ERR wrong number of arguments for 'set' command"},
		{"no args", nil, "", "", SetOptions{}, "ERR wrong number of arguments for 'set' command"},
		{"NX and XX", []string{"k", "v", "NX", "XX"}, "", "", SetOptions{}, "ERR syntax error"},
		{"XX and NX", []string{"k", "v", "XX", "NX"}, "", "", SetOptions{}, "ERR syntax error"},
		{"duplicate NX", []string{"k", "v", "NX", "NX"}, "", "", SetOptions{}, "ERR syntax error"},
		{"EX and PX", []string{"k", "v", "EX", "1", "PX", "1"}, "", "", SetOptions{}, "ERR syntax error"},
		{"EX missing value", []string{"k", "v", "EX"}, "", "", SetOptions{}, "ERR syntax error"},
		{"unknown option", []string{"k", "v", "FOO"}, "", "", SetOptions{}, "ERR syntax error"},
		{"EX zero", []string{"k", "v", "EX", "0"}, "", "", SetOptions{}, "ERR invalid expire time in 'set' command"},
		{"PX negative", []string{"k", "v", "PX", "-5"}, "", "", SetOptions{}, "ERR invalid expire time in 'set' command"},
		{"EX not a number", []string{"k", "v", "EX", "abc"}, "", "", SetOptions{}, "ERR invalid expire time in 'set' command"},
		{"EX overflow", []string{"k", "v", "EX", "9223372036854775807"}, "", "", SetOptions{}, "ERR invalid expire time in 'set' command"},
		{"PX overflow", []string{"k", "v", "PX", "9223372036854775807"}, "", "", SetOptions{}, "ERR invalid expire time in 'set' command"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key, value, opts, err := parseSetArgs(tt.args)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if key != tt.key || value != tt.value || opts != tt.opts {
				t.Fatalf("got (%q, %q, %+v), want (%q, %q, %+v)", key, value, opts, tt.key, tt.value, tt.opts)
			}
		})
	}
}
