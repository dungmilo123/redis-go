package main

import (
	"errors"
	"fmt"
)

// Client-visible Redis error strings shared by Store, parsers, and command handlers.
var ErrWrongType = errors.New("WRONGTYPE Operation against a key holding the wrong kind of value")

var ErrNotIntegerOrOutOfRange = errors.New("ERR value is not an integer or out of range")

var ErrNotValidFloat = errors.New("ERR value is not a valid float")

var ErrSyntax = errors.New("ERR syntax error")

var ErrEmptyCommand = errors.New("ERR empty command")

var ErrTimeoutNotFloatOrOutOfRange = errors.New("ERR timeout is not a float or out of range")

var ErrTimeoutNegative = errors.New("ERR timeout is negative")

var ErrInvalidExpireTimeSet = errors.New("ERR invalid expire time in 'set' command")

func unknownCommandError(name string) RESPValue {
	return ErrorValue(fmt.Sprintf("ERR unknown command '%s'", name))
}
