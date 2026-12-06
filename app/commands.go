package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

func executeCommand(store *Store, args []string, isInBatchMode bool) CommandResult {
	if len(args) == 0 {
		return CommandResult{Response: ErrorValue("ERR empty command")}
	}

	command := strings.ToUpper(args[0])

	switch command {
	case "PING":
		return CommandResult{Response: handlePing(args[1:])}
	case "ECHO":
		return CommandResult{Response: handleEcho(args[1:])}
	case "SET":
		return CommandResult{Response: handleSet(store, args[1:])}
	case "GET":
		return CommandResult{Response: handleGet(store, args[1:])}
	case "RPUSH":
		return CommandResult{Response: handleRPush(store, args[1:])}
	case "LPUSH":
		return CommandResult{Response: handleLPush(store, args[1:])}
	case "LPOP":
		return CommandResult{Response: handleLPop(store, args[1:])}
	case "LRANGE":
		return CommandResult{Response: handleLRange(store, args[1:])}
	case "LLEN":
		return CommandResult{Response: handleLLen(store, args[1:])}
	case "BLPOP":
		return handleBLPop(store, args[1:], isInBatchMode)
	case "INCR":
		return CommandResult{Response: handleIncr(store, args[1:])}
	default:
		return CommandResult{Response: ErrorValue(
			fmt.Sprintf("ERR unknown command '%s'", args[0]))}
	}
}

func handlePing(args []string) RESPValue {
	switch len(args) {
	case 0:
		return Simple("PONG")

	case 1:
		return Bulk(args[0])

	default:
		return ErrorValue("ERR wrong number of arguments for 'ping' command")
	}
}

func handleEcho(args []string) RESPValue {
	if len(args) != 1 {
		return ErrorValue("ERR wrong number of arguments for 'echo' command")
	}

	return Bulk(args[0])
}

func handleSet(store *Store, args []string) RESPValue {
	key, value, opts, err := parseSetArgs(args)
	if err != nil {
		return ErrorValue(err.Error())
	}

	var expiration time.Time

	if opts.Expiration > 0 {
		expiration = time.Now().Add(opts.Expiration)
	}

	if opts.NX {
		if !store.SetIfAbsent(key, value, expiration) {
			return NullBulk()
		}
		return Simple("OK")
	}

	if opts.XX {
		if !store.SetIfPresent(key, value, expiration) {
			return NullBulk()
		}
		return Simple("OK")
	}

	store.Set(key, value, expiration)

	return Simple("OK")
}

func handleGet(store *Store, args []string) RESPValue {
	if len(args) != 1 {
		return ErrorValue(
			"ERR wrong number of arguments for 'get' command",
		)
	}

	value, exists, err := store.GetString(args[0])
	if err != nil {
		return ErrorValue(err.Error())
	}

	if !exists {
		return NullBulk()
	}

	return Bulk(value)
}

func handleRPush(store *Store, args []string) RESPValue {
	if len(args) < 2 {
		return ErrorValue(
			"ERR wrong number of arguments for 'rpush' command",
		)
	}

	length, err := store.RPush(args[0], args[1:]...)
	if err != nil {
		return ErrorValue(err.Error())
	}

	return IntegerValue(int64(length))
}

func handleLPush(store *Store, args []string) RESPValue {
	if len(args) < 2 {
		return ErrorValue(
			"ERR wrong number of arguments for 'lpush' command",
		)
	}

	length, err := store.LPush(args[0], args[1:]...)
	if err != nil {
		return ErrorValue(err.Error())
	}

	return IntegerValue(int64(length))
}

func handleLRange(store *Store, args []string) RESPValue {
	if len(args) != 3 {
		return ErrorValue(
			"ERR wrong number of arguments for 'lrange' command",
		)
	}

	start, err := strconv.Atoi(args[1])
	if err != nil {
		return ErrorValue("ERR value is not an integer or out of range")
	}

	stop, err := strconv.Atoi(args[2])
	if err != nil {
		return ErrorValue("ERR value is not an integer or out of range")
	}

	elements, err := store.LRange(args[0], start, stop)
	if err != nil {
		return ErrorValue(err.Error())
	}

	items := make([]RESPValue, len(elements))
	for i, element := range elements {
		items[i] = Bulk(element)
	}

	return ArrayValue(items...)
}

func handleLLen(store *Store, args []string) RESPValue {
	if len(args) != 1 {
		return ErrorValue(
			"ERR wrong number of arguments for 'llen' command",
		)
	}

	length, err := store.LLen(args[0])
	if err != nil {
		return ErrorValue(err.Error())
	}

	return IntegerValue(int64(length))
}

func handleLPop(store *Store, args []string) RESPValue {
	if len(args) < 1 || len(args) > 2 {
		return ErrorValue(
			"ERR wrong number of arguments for 'lpop' command",
		)
	}

	if len(args) == 1 {
		result, err := store.LPop(args[0], 1)
		if err != nil {
			return ErrorValue(err.Error())
		}

		if len(result) == 0 {
			return NullBulk()
		}

		return Bulk(result[0])
	} else {
		count, err := strconv.Atoi(args[1])
		if err != nil {
			return ErrorValue("ERR value is not an integer or out of range")
		}
		result, err := store.LPop(args[0], count)
		if err != nil {
			return ErrorValue(err.Error())
		}
		items := make([]RESPValue, len(result))
		for i, element := range result {
			items[i] = Bulk(element)
		}
		return ArrayValue(items...)
	}
}

// handleBLPop never blocks. If nothing is available, it returns a registered waiter plus the absolute deadline, the connection gorountine does the waiting
func handleBLPop(store *Store, args []string, isInBatchMode bool) CommandResult {
	if len(args) < 2 {
		return CommandResult{Response: ErrorValue(
			"ERR wrong number of arguments for 'blpop' command",
		)}
	}

	timeout, err := parseBLPopTimeout(args[len(args)-1])
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	keys := args[:len(args)-1]

	// inBatchMode, so the BLPOP will try and return immediately, no waiter
	if isInBatchMode {
		result, found, err := store.TryBLPop(keys)
		if err != nil {
			return CommandResult{Response: ErrorValue(err.Error())}
		}
		if !found {
			return CommandResult{Response: NullArrayValue()}
		}
		return CommandResult{Response: ArrayValue(
			Bulk(result.Key), Bulk(result.Value),
		)}
	}
	result, found, waiter, err := store.StartBLPop(keys)
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}
	if found {
		return CommandResult{Response: ArrayValue(
			Bulk(result.Key), Bulk(result.Value),
		)}
	}

	// Zero deadline == wait forever. Otherwise compute the absolute deadline now, so any scheduling delay between registering the waiter and calling WaitBLPop does not extend the effective timeout
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}

	return CommandResult{Waiter: waiter, Deadline: deadline}
}

func parseBLPopTimeout(arg string) (time.Duration, error) {
	seconds, err := strconv.ParseFloat(arg, 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return 0, fmt.Errorf("ERR timeout is not a float or out of range")
	}
	if seconds < 0 {
		return 0, fmt.Errorf("ERR timeout is negative")
	}
	maxDuration := time.Duration(1<<63 - 1)
	if seconds >= float64(maxDuration)/float64(time.Second) {
		return 0, fmt.Errorf("ERR timeout is not a float or out of range")
	}
	timeout := time.Duration(seconds * float64(time.Second))
	if seconds > 0 && timeout == 0 {
		timeout = time.Nanosecond
	}
	return timeout, nil
}

func handleIncr(store *Store, args []string) RESPValue {
	if len(args) != 1 {
		return ErrorValue(
			"ERR wrong number of arguments for 'incr' command",
		)
	}
	result, err := store.Incr(args[0])
	if err != nil {
		return ErrorValue(err.Error())
	}
	return IntegerValue(result)
}
