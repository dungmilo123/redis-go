package main

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

// executeCommand dispatches one command line through the command table, which
// owns arity validation for normal dispatch and MULTI queueing alike.
func executeCommand(store *Store, args []string, isInBatchMode bool) CommandResult {
	if len(args) == 0 {
		return CommandResult{Response: ErrorValue("ERR empty command")}
	}

	entry, ok := lookupCommand(args[0])
	if !ok {
		return CommandResult{Response: ErrorValue(
			fmt.Sprintf("ERR unknown command '%s'", args[0]))}
	}
	if !arityOK(entry, len(args)) {
		return CommandResult{Response: arityError(args[0])}
	}

	return entry.run(store, args[1:], isInBatchMode)
}

func handlePing(_ *Store, args []string, _ bool) CommandResult {
	switch len(args) {
	case 0:
		return CommandResult{Response: Simple("PONG")}

	case 1:
		return CommandResult{Response: Bulk(args[0])}

	default:
		// PING's negative arity sets only the minimum; the optional message is
		// capped at one argument here.
		return CommandResult{Response: arityError("ping")}
	}
}

func handleEcho(_ *Store, args []string, _ bool) CommandResult {
	return CommandResult{Response: Bulk(args[0])}
}

func handleSet(store *Store, args []string, _ bool) CommandResult {
	key, value, opts, err := parseSetArgs(args)
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	var expiration time.Time

	if opts.Expiration > 0 {
		expiration = store.Now().Add(opts.Expiration)
	}

	if opts.NX {
		if !store.SetIfAbsent(key, value, expiration) {
			return CommandResult{Response: NullBulk()}
		}
		return CommandResult{Response: Simple("OK")}
	}

	if opts.XX {
		if !store.SetIfPresent(key, value, expiration) {
			return CommandResult{Response: NullBulk()}
		}
		return CommandResult{Response: Simple("OK")}
	}

	store.Set(key, value, expiration)

	return CommandResult{Response: Simple("OK")}
}

func handleGet(store *Store, args []string, _ bool) CommandResult {
	value, exists, err := store.GetString(args[0])
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	if !exists {
		return CommandResult{Response: NullBulk()}
	}

	return CommandResult{Response: Bulk(value)}
}

func handleRPush(store *Store, args []string, _ bool) CommandResult {
	length, err := store.RPush(args[0], args[1:]...)
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	return CommandResult{Response: IntegerValue(int64(length))}
}

func handleLPush(store *Store, args []string, _ bool) CommandResult {
	length, err := store.LPush(args[0], args[1:]...)
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	return CommandResult{Response: IntegerValue(int64(length))}
}

func handleLRange(store *Store, args []string, _ bool) CommandResult {
	start, err := strconv.Atoi(args[1])
	if err != nil {
		return CommandResult{
			Response: ErrorValue("ERR value is not an integer or out of range"),
		}
	}

	stop, err := strconv.Atoi(args[2])
	if err != nil {
		return CommandResult{
			Response: ErrorValue("ERR value is not an integer or out of range"),
		}
	}

	elements, err := store.LRange(args[0], start, stop)
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	items := make([]RESPValue, len(elements))
	for i, element := range elements {
		items[i] = Bulk(element)
	}

	return CommandResult{Response: ArrayValue(items...)}
}

func handleLLen(store *Store, args []string, _ bool) CommandResult {
	length, err := store.LLen(args[0])
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	return CommandResult{Response: IntegerValue(int64(length))}
}

func handleLPop(store *Store, args []string, _ bool) CommandResult {
	// LPOP's negative arity sets only the minimum; the optional count is capped
	// at one argument here.
	if len(args) > 2 {
		return CommandResult{Response: arityError("lpop")}
	}

	if len(args) == 1 {
		result, err := store.LPop(args[0], 1)
		if err != nil {
			return CommandResult{Response: ErrorValue(err.Error())}
		}

		if len(result) == 0 {
			return CommandResult{Response: NullBulk()}
		}

		return CommandResult{Response: Bulk(result[0])}
	}

	count, err := strconv.Atoi(args[1])
	if err != nil {
		return CommandResult{
			Response: ErrorValue("ERR value is not an integer or out of range"),
		}
	}
	result, err := store.LPop(args[0], count)
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}
	items := make([]RESPValue, len(result))
	for i, element := range result {
		items[i] = Bulk(element)
	}
	return CommandResult{Response: ArrayValue(items...)}
}

// blPopReply is the single owner of BLPOP's [key, value] reply shape; the
// immediate, in-batch, and post-wait paths all return it.
func blPopReply(result BLPopResult) RESPValue {
	return ArrayValue(Bulk(result.Key), Bulk(result.Value))
}

// Await resolves a command result into the reply sent to the client. It blocks
// the calling connection goroutine while a registered waiter is pending; the
// executor never calls it.
func (result CommandResult) Await(store *Store) RESPValue {
	if result.Waiter == nil {
		return result.Response
	}

	r, found := store.WaitBLPop(result.Waiter, result.Deadline)
	if !found {
		return NullArrayValue()
	}
	return blPopReply(r)
}

// handleBLPop never blocks. If nothing is available, it returns a registered waiter plus the absolute deadline, the connection gorountine does the waiting
func handleBLPop(store *Store, args []string, isInBatchMode bool) CommandResult {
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
		return CommandResult{Response: blPopReply(result)}
	}
	result, found, waiter, err := store.StartBLPop(keys)
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}
	if found {
		return CommandResult{Response: blPopReply(result)}
	}

	// Zero deadline == wait forever. Otherwise compute the absolute deadline now, so any scheduling delay between registering the waiter and calling WaitBLPop does not extend the effective timeout
	var deadline time.Time
	if timeout > 0 {
		deadline = store.Now().Add(timeout)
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

func handleIncr(store *Store, args []string, _ bool) CommandResult {
	result, err := store.Incr(args[0])
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}
	return CommandResult{Response: IntegerValue(result)}
}

func handleSAdd(store *Store, args []string, _ bool) CommandResult {
	added, err := store.SAdd(args[0], args[1:]...)
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	return CommandResult{Response: IntegerValue(int64(added))}
}

func handleSIsMember(store *Store, args []string, _ bool) CommandResult {
	isMember, err := store.SIsMember(args[0], args[1])
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}
	if isMember {
		return CommandResult{Response: IntegerValue(1)}
	}
	return CommandResult{Response: IntegerValue(0)}
}

func handleSRem(store *Store, args []string, _ bool) CommandResult {
	removed, err := store.SRem(args[0], args[1:]...)
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	return CommandResult{Response: IntegerValue(int64(removed))}
}

func handleSMembers(store *Store, args []string, _ bool) CommandResult {
	members, err := store.SMembers(args[0])
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	result := make([]RESPValue, len(members))
	for i, m := range members {
		result[i] = Bulk(m)
	}

	return CommandResult{Response: ArrayValue(result...)}
}

func handleSCard(store *Store, args []string, _ bool) CommandResult {
	card, err := store.SCard(args[0])
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	return CommandResult{Response: IntegerValue(int64(card))}
}

func formatScore(score float64) string {
	switch {
	case math.IsInf(score, 1):
		return "inf"
	case math.IsInf(score, -1):
		return "-inf"
	default:
		return strconv.FormatFloat(score, 'g', -1, 64)
	}
}

func parseZAdd(args []string) ([]ScoredMember, error) {
	// Redis syntax is score member [score member ...], so the count is even.
	if len(args)%2 != 0 {
		return []ScoredMember{}, fmt.Errorf("ERR syntax error")
	}
	scoredMemberPair := []ScoredMember{}
	for i := 0; i < len(args); i += 2 {
		score, err := strconv.ParseFloat(args[i], 64)
		if err != nil || math.IsNaN(score) {
			return []ScoredMember{}, fmt.Errorf("ERR value is not a valid float")
		}
		scoredMemberPair = append(scoredMemberPair, ScoredMember{args[i+1], score})
	}

	return scoredMemberPair, nil
}

func handleZAdd(store *Store, args []string, _ bool) CommandResult {
	scoredMemberPair, err := parseZAdd(args[1:])
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}
	added, err := store.ZAdd(args[0], scoredMemberPair...)
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}
	return CommandResult{Response: IntegerValue(int64(added))}
}

func handleZScore(store *Store, args []string, _ bool) CommandResult {
	score, exists, err := store.ZScore(args[0], args[1])
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}
	if !exists {
		return CommandResult{Response: NullBulk()}
	}
	return CommandResult{Response: Bulk(formatScore(score))}
}

func handleZCard(store *Store, args []string, _ bool) CommandResult {
	card, err := store.ZCard(args[0])
	if err != nil {
		return CommandResult{Response: ErrorValue(err.Error())}
	}

	return CommandResult{Response: IntegerValue(int64(card))}
}
