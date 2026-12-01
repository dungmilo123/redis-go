package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type SetOptions struct {
	NX         bool
	XX         bool
	Expiration time.Duration
}

func parseSetArgs(args []string) (string, string, SetOptions, error) {
	if len(args) < 2 {
		return "", "", SetOptions{}, fmt.Errorf("ERR wrong number of arguments for 'set' command")
	}

	key := args[0]
	value := args[1]

	var opts SetOptions

	for i := 2; i < len(args); i++ {
		option := strings.ToUpper(args[i])

		switch option {
		case "NX":
			if opts.NX || opts.XX {
				return "", "", SetOptions{}, fmt.Errorf("ERR syntax error")
			}
			opts.NX = true

		case "XX":
			if opts.XX || opts.NX {
				return "", "", SetOptions{}, fmt.Errorf("ERR syntax error")
			}
			opts.XX = true

		case "EX", "PX":
			if opts.Expiration != 0 {
				return "", "", SetOptions{}, fmt.Errorf("ERR syntax error")
			}

			if i+1 >= len(args) {
				return "", "", SetOptions{}, fmt.Errorf("ERR syntax error")
			}

			n, err := strconv.ParseInt(args[i+1], 10, 64)
			if err != nil || n <= 0 {
				return "", "", SetOptions{}, fmt.Errorf("ERR invalid expire time in '%s' command", "set")
			}

			var duration time.Duration

			switch option {
			case "EX":
				if n > int64(^uint64(0)>>1)/int64(time.Second) {
					return "", "", SetOptions{}, fmt.Errorf("ERR invalid expire time in 'set' command")
				}
				duration = time.Duration(n) * time.Second

			case "PX":
				if n > int64(^uint64(0)>>1)/int64(time.Millisecond) {
					return "", "", SetOptions{}, fmt.Errorf("ERR invalid expire time in 'set' command")
				}
				duration = time.Duration(n) * time.Millisecond
			}

			opts.Expiration = duration
			i++

		default:
			return "", "", SetOptions{}, fmt.Errorf("ERR syntax error")
		}
	}
	return key, value, opts, nil
}
