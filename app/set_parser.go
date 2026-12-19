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
				return "", "", SetOptions{}, ErrSyntax
			}
			opts.NX = true

		case "XX":
			if opts.XX || opts.NX {
				return "", "", SetOptions{}, ErrSyntax
			}
			opts.XX = true

		case "EX", "PX":
			if opts.Expiration != 0 {
				return "", "", SetOptions{}, ErrSyntax
			}

			if i+1 >= len(args) {
				return "", "", SetOptions{}, ErrSyntax
			}

			n, err := strconv.ParseInt(args[i+1], 10, 64)
			if err != nil || n <= 0 {
				return "", "", SetOptions{}, ErrInvalidExpireTimeSet
			}

			var duration time.Duration

			switch option {
			case "EX":
				if n > int64(^uint64(0)>>1)/int64(time.Second) {
					return "", "", SetOptions{}, ErrInvalidExpireTimeSet
				}
				duration = time.Duration(n) * time.Second

			case "PX":
				if n > int64(^uint64(0)>>1)/int64(time.Millisecond) {
					return "", "", SetOptions{}, ErrInvalidExpireTimeSet
				}
				duration = time.Duration(n) * time.Millisecond
			}

			opts.Expiration = duration
			i++

		default:
			return "", "", SetOptions{}, ErrSyntax
		}
	}
	return key, value, opts, nil
}
