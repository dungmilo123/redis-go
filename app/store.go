package main

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"
)

type (
	StoredValueType uint8
	WaiterState     uint8
)

const (
	waiterWaiting WaiterState = iota
	waiterServed
	waiterCancelled
)

const (
	StringValue StoredValueType = iota
	ListValue
	SetValue
	SortedSetValue
)

var ErrWrongType = errors.New(
	"WRONGTYPE Operation against a key holding the wrong kind of value",
)

var ErrNotIntegerOrOutOfRange = errors.New(
	"ERR value is not an integer or out of range",
)

type BLPopResult struct {
	Key   string
	Value string
}

type ScoredMember struct {
	Member string
	Score  float64
}

type Waiter struct {
	notify chan struct{}
	keys   []string
	result BLPopResult
	state  WaiterState
}

type Entry struct {
	Type      StoredValueType
	Value     string
	List      []string
	Set       map[string]struct{}
	SortedSet *SortedSet
	ExpiresAt time.Time
}

type SortedSet struct {
	valueMap     map[string]float64 //member to score map
	sortedMember []string           //member list sorted by score, tie-break by name
}

type Store struct {
	mu       sync.RWMutex
	data     map[string]Entry
	waiters  map[string][]*Waiter
	versions map[string]uint64 // per-key version
	now      func() time.Time
}

func NewStore() *Store {
	return newStoreWithClock(time.Now)
}

// newStoreWithClock builds a store whose time-dependent decisions — expiry
// checks, SET EX/PX expirations, and BLPOP deadlines — read now. Tests inject a
// fake clock; production always passes time.Now.
func newStoreWithClock(now func() time.Time) *Store {
	return &Store{
		data:     make(map[string]Entry),
		waiters:  make(map[string][]*Waiter),
		versions: make(map[string]uint64),
		now:      now,
	}
}

// Now reports the store's current time from its injected clock.
func (s *Store) Now() time.Time {
	return s.now()
}

// Set stores a string value, replacing any existing value and expiry.
func (s *Store) Set(key, value string, expiration time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.putEntryLocked(key, Entry{
		Type:      StringValue,
		Value:     value,
		ExpiresAt: expiration,
	})
}

// Get returns false for missing keys and keys that do not contain a string.
func (s *Store) Get(key string) (string, bool) {
	value, exists, err := s.GetString(key)
	if err != nil || !exists {
		return "", false
	}

	return value, true
}

// GetString distinguishes a missing key from a key holding another type.
func (s *Store) GetString(key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.liveEntryLocked(key)
	if !exists {
		return "", false, nil
	}

	if entry.Type != StringValue {
		return "", true, ErrWrongType
	}

	return entry.Value, true, nil
}

// SetIfAbsent stores a string only when the key does not exist.
func (s *Store) SetIfAbsent(
	key, value string,
	expiration time.Time,
) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.peekEntryLocked(key); exists {
		return false
	}

	s.putEntryLocked(key, Entry{
		Type:      StringValue,
		Value:     value,
		ExpiresAt: expiration,
	})

	return true
}

// SetIfPresent stores a string only when the key already exists.
// The existing value's type and expiry are replaced.
func (s *Store) SetIfPresent(
	key, value string,
	expiration time.Time,
) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.liveEntryLocked(key); !exists {
		return false
	}

	s.putEntryLocked(key, Entry{
		Type:      StringValue,
		Value:     value,
		ExpiresAt: expiration,
	})

	return true
}

// RPush appends elements to a list, creating the list if necessary.
func (s *Store) RPush(key string, elements ...string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.peekEntryLocked(key)

	if !exists {
		entry = Entry{
			Type: ListValue,
			List: make([]string, 0, len(elements)),
		}
	} else if entry.Type != ListValue {
		return 0, ErrWrongType
	}

	entry.List = append(entry.List, elements...)

	// Capture the length immediately after pushing
	// Serving blocked clients may subsequently shorten the list
	length := len(entry.List)

	s.serveWaitersLocked(key, &entry)

	if len(entry.List) == 0 {
		s.deleteEntryLocked(key)
	} else {
		s.putEntryLocked(key, entry)
	}

	return length, nil
}

// LPush prepends elements to a list, creating the list if necessary
func (s *Store) LPush(key string, elements ...string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.peekEntryLocked(key)

	if !exists {
		entry = Entry{
			Type: ListValue,
			List: make([]string, 0, len(elements)),
		}
	} else if entry.Type != ListValue {
		return 0, ErrWrongType
	}

	// LPUSH k a b -> b a
	newList := make([]string, len(elements)+len(entry.List))

	for i, element := range elements {
		newList[len(elements)-1-i] = element
	}

	copy(newList[len(elements):], entry.List)
	entry.List = newList

	length := len(entry.List)

	s.serveWaitersLocked(key, &entry)

	if len(entry.List) == 0 {
		s.deleteEntryLocked(key)
	} else {
		s.putEntryLocked(key, entry)
	}

	return length, nil
}

// LPop removes and returns up to count elements from the head of a list
func (s *Store) LPop(key string, count int) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.liveEntryLocked(key)
	if !exists {
		return []string{}, nil
	}

	if entry.Type != ListValue {
		return nil, ErrWrongType
	}

	if count <= 0 {
		return []string{}, nil
	}

	n := min(count, len(entry.List))
	if n == 0 {
		s.deleteEntryLocked(key)
		return []string{}, nil
	}

	popped := make([]string, n)
	copy(popped, entry.List[:n])

	entry.List = entry.List[n:]

	if len(entry.List) == 0 {
		s.deleteEntryLocked(key)
	} else {
		s.putEntryLocked(key, entry)
	}

	return popped, nil
}

// StartBLPop tries an immediate pop, else registers a waiter
func (s *Store) StartBLPop(keys []string) (BLPopResult, bool, *Waiter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	result, found, err := s.tryPopLocked(keys)
	if err != nil || found {
		return result, found, nil, err
	}

	// No element, register a waiter
	waiter := &Waiter{
		notify: make(chan struct{}),
		keys:   append([]string(nil), keys...),
		state:  waiterWaiting,
	}

	for _, key := range keys {
		s.waiters[key] = append(s.waiters[key], waiter)
	}

	return BLPopResult{}, false, waiter, nil
}

// WaitBLPop blocks until the waiter is served or the deadline passes.
// The deadline is measured on the store's clock, not the wall clock, so a
// deadline must be built from Store.Now; the wait itself parks on a real timer
// for the remaining duration.
// Zero deadline means wait forever
func (s *Store) WaitBLPop(waiter *Waiter, deadline time.Time) (BLPopResult, bool) {
	if deadline.IsZero() {
		<-waiter.notify
		return waiter.result, true
	}

	remaining := deadline.Sub(s.now())
	if remaining <= 0 {
		return s.cancelWaiter(waiter)
	}

	timer := time.NewTimer(remaining)
	defer timer.Stop()

	select {
	case <-waiter.notify:
		return waiter.result, true
	case <-timer.C:
		return s.cancelWaiter(waiter)
	}
}

func (s *Store) cancelWaiter(waiter *Waiter) (BLPopResult, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if waiter.state == waiterServed {
		return waiter.result, true
	}
	waiter.state = waiterCancelled
	s.removeWaiterLocked(waiter)
	return BLPopResult{}, false
}

// CancelWaiter abandons a registered waiter. Safe on a served waiter
// Used defensively by the batch executor
func (s *Store) CancelWaiter(waiter *Waiter) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if waiter.state == waiterServed {
		return
	}
	waiter.state = waiterCancelled
	s.removeWaiterLocked(waiter)
	return
}

// TryBLPop pops immediately, never registers a waiter
// Used for BLPOP inside MULTI/EXEC, where blocking is not allowed
func (s *Store) TryBLPop(keys []string) (BLPopResult, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.tryPopLocked(keys)
}

func (s *Store) BLPop(keys []string, timeout time.Duration) (BLPopResult, bool, error) {
	result, found, waiter, err := s.StartBLPop(keys)
	if err != nil || found {
		return result, found, err
	}
	var deadline time.Time
	if timeout > 0 {
		deadline = s.now().Add(timeout)
	}
	result, found = s.WaitBLPop(waiter, deadline)
	return result, found, nil
}

// LRange returns a copy of the list elements in the inclusive range.
// Negative indexes are counted from the end of the list.
func (s *Store) LRange(
	key string,
	start, stop int,
) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.liveEntryLocked(key)
	if !exists {
		return []string{}, nil
	}

	if entry.Type != ListValue {
		return nil, ErrWrongType
	}

	length := len(entry.List)

	// Convert negative indexes into indexes from the beginning.
	if start < 0 {
		start += length
	}
	if stop < 0 {
		stop += length
	}

	// Clamp the range to valid list boundaries.
	if start < 0 {
		start = 0
	}
	if stop >= length {
		stop = length - 1
	}

	// The stop index is inclusive.
	if start >= length || start > stop || stop < 0 {
		return []string{}, nil
	}

	result := make([]string, stop-start+1)
	copy(result, entry.List[start:stop+1])

	return result, nil
}

// LLen returns the number of elements in a list
func (s *Store) LLen(key string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.liveEntryLocked(key)
	if !exists {
		return 0, nil
	}

	if entry.Type != ListValue {
		return 0, ErrWrongType
	}

	return len(entry.List), nil
}

// Incr increment the integer value stored at key by 1 and return the new value
func (s *Store) Incr(key string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.peekEntryLocked(key)

	if !exists {
		s.putEntryLocked(key, Entry{
			Type:  StringValue,
			Value: "1",
		})
		return 1, nil
	}

	if entry.Type != StringValue {
		return 0, ErrWrongType
	}

	value, err := strconv.ParseInt(entry.Value, 10, 64)
	if err != nil {
		return 0, ErrNotIntegerOrOutOfRange
	}

	if value == math.MaxInt64 {
		return 0, ErrNotIntegerOrOutOfRange
	}

	value++
	entry.Value = strconv.FormatInt(value, 10)
	s.putEntryLocked(key, entry)

	return value, nil
}

func (s *Store) isExpiredEntry(entry Entry) bool {
	return !entry.ExpiresAt.IsZero() &&
		!s.now().Before(entry.ExpiresAt)
}

// peekEntryLocked reports key's live entry without changing the store. A stale
// entry reads as absent but is left for the caller's write to replace, so
// expiry followed by a write bumps the version exactly once.
// Callers must hold s.mu.
func (s *Store) peekEntryLocked(key string) (Entry, bool) {
	entry, exists := s.data[key]
	if !exists || s.isExpiredEntry(entry) {
		return Entry{}, false
	}

	return entry, true
}

// liveEntryLocked returns key's live entry, expiring a stale one first. The
// stale entry is deleted and its version bumped exactly once, so lazy expiry
// stays observable to WATCH; missing and stale keys both report false.
// Callers must hold s.mu.
func (s *Store) liveEntryLocked(key string) (Entry, bool) {
	entry, exists := s.data[key]
	if !exists {
		return Entry{}, false
	}

	if s.isExpiredEntry(entry) {
		s.deleteEntryLocked(key)
		return Entry{}, false
	}

	return entry, true
}

// putEntryLocked stores entry and bumps its key's version exactly once.
// Callers must hold s.mu.
func (s *Store) putEntryLocked(key string, entry Entry) {
	s.data[key] = entry
	s.versions[key]++
}

// deleteEntryLocked removes key and bumps its version exactly once.
// Callers must hold s.mu.
func (s *Store) deleteEntryLocked(key string) {
	delete(s.data, key)
	s.versions[key]++
}

func (s *Store) removeWaiterLocked(waiter *Waiter) {
	for _, key := range waiter.keys {
		queue := s.waiters[key]
		filtered := queue[:0]

		for _, queued := range queue {
			if queued != waiter {
				filtered = append(filtered, queued)
			}
		}

		if len(filtered) == 0 {
			delete(s.waiters, key)
		} else {
			s.waiters[key] = filtered
		}
	}
}

func (s *Store) nextWaiterLocked(key string) *Waiter {
	queue := s.waiters[key]

	for len(queue) > 0 {
		waiter := queue[0]
		queue = queue[1:]

		if len(queue) == 0 {
			delete(s.waiters, key)
		} else {
			s.waiters[key] = queue
		}

		if waiter.state == waiterWaiting {
			return waiter
		}
	}

	return nil
}

func (s *Store) serveWaitersLocked(key string, entry *Entry) {
	for len(entry.List) > 0 {
		waiter := s.nextWaiterLocked(key)
		if waiter == nil {
			return
		}

		element := entry.List[0]
		entry.List = entry.List[1:]

		// Complete this waiter
		waiter.result = BLPopResult{
			Key:   key,
			Value: element,
		}
		waiter.state = waiterServed

		// A waiter can be registered on multiple keys
		// Remove it from all remanining queues
		s.removeWaiterLocked(waiter)

		// Wake its goroutine
		close(waiter.notify)
	}
}

// tryPopLocked attempts an immediate pop from first key with elements
func (s *Store) tryPopLocked(keys []string) (BLPopResult, bool, error) {
	for _, key := range keys {
		entry, exists := s.liveEntryLocked(key)
		if !exists {
			continue
		}
		if entry.Type != ListValue {
			return BLPopResult{}, false, ErrWrongType
		}
		if len(entry.List) == 0 {
			continue
		}

		result := BLPopResult{Key: key, Value: entry.List[0]}
		entry.List = entry.List[1:]
		if len(entry.List) == 0 {
			s.deleteEntryLocked(key)
		} else {
			s.putEntryLocked(key, entry)
		}
		return result, true, nil
	}
	return BLPopResult{}, false, nil
}

// WatchVersions returns each key's current version, expiring stale entries first.
func (s *Store) WatchVersions(keys []string) map[string]uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := make(map[string]uint64, len(keys))
	for _, key := range keys {
		// Reading the live entry expires a stale one before its version is read.
		s.liveEntryLocked(key)
		result[key] = s.versions[key]
	}
	return result
}

// SnapshotChanged reports whether any key in snapshot has changed since it was taken.
func (s *Store) SnapshotChanged(snapshot map[string]uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	for key, version := range snapshot {
		// Matching WatchVersions, expiry is a change WATCH must observe.
		s.liveEntryLocked(key)
		if version != s.versions[key] {
			return true
		}
	}

	return false
}

func (s *Store) SAdd(key string, members ...string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.peekEntryLocked(key)
	if !exists {
		entry = Entry{
			Type: SetValue,
			Set:  make(map[string]struct{}, len(members)),
		}
	} else if entry.Type != SetValue {
		return 0, ErrWrongType
	}

	added := 0
	for _, member := range members {
		if _, exists := entry.Set[member]; !exists {
			entry.Set[member] = struct{}{}
			added++
		}
	}

	// A duplicate-only SADD changes nothing, so it must not bump the key's
	// version and invalidate a WATCH.
	if added == 0 {
		return 0, nil
	}

	s.putEntryLocked(key, entry)

	return added, nil
}

func (s *Store) SIsMember(key string, member string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.liveEntryLocked(key)
	if !exists {
		return false, nil
	}

	if entry.Type != SetValue {
		return false, ErrWrongType
	}

	_, exists = entry.Set[member]
	return exists, nil
}

func (s *Store) SRem(key string, members ...string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.liveEntryLocked(key)
	if !exists {
		return 0, nil
	}
	if entry.Type != SetValue {
		return 0, ErrWrongType
	}

	removed := 0
	for _, member := range members {
		if _, exists := entry.Set[member]; exists {
			delete(entry.Set, member)
			removed++
		}
	}

	// A SREM that matches no member changes nothing, so it must not bump the
	// key's version and invalidate a WATCH.
	if removed == 0 {
		return 0, nil
	}

	if len(entry.Set) == 0 {
		s.deleteEntryLocked(key)
	} else {
		s.putEntryLocked(key, entry)
	}

	return removed, nil
}

// SMembers returns every member of the set stored at key. Set iteration order
// is unspecified, so callers must not rely on the order.
func (s *Store) SMembers(key string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.liveEntryLocked(key)
	if !exists {
		return []string{}, nil
	}

	if entry.Type != SetValue {
		return nil, ErrWrongType
	}

	members := make([]string, 0, len(entry.Set))
	for member := range entry.Set {
		members = append(members, member)
	}

	return members, nil
}

// SCard returns the number of members in the set stored at key.
func (s *Store) SCard(key string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.liveEntryLocked(key)
	if !exists {
		return 0, nil
	}

	if entry.Type != SetValue {
		return 0, ErrWrongType
	}

	return len(entry.Set), nil
}

// ZAdd return the number of newly added members
func (s *Store) ZAdd(key string, pairs ...ScoredMember) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.peekEntryLocked(key)
	if !exists {
		entry = Entry{
			Type: SortedSetValue,
			SortedSet: &SortedSet{
				valueMap:     make(map[string]float64, len(pairs)),
				sortedMember: []string{},
			},
		}
	} else if entry.Type != SortedSetValue {
		return 0, ErrWrongType
	}

	added := 0
	changed := false
	for _, member := range pairs {
		_, exists := entry.SortedSet.valueMap[member.Member]
		if !exists {
			entry.SortedSet.valueMap[member.Member] = member.Score
			entry.SortedSet.sortedMember = append(entry.SortedSet.sortedMember, member.Member)
			added++
			changed = true
		} else {
			// existed member, so update their score and dont increase the added count
			if entry.SortedSet.valueMap[member.Member] != member.Score {
				entry.SortedSet.valueMap[member.Member] = member.Score
				changed = true
			}
		}
	}

	// Re-establish the sortedMember order
	slices.SortFunc(entry.SortedSet.sortedMember, func(a, b string) int {
		if c := cmp.Compare(
			entry.SortedSet.valueMap[a],
			entry.SortedSet.valueMap[b],
		); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})

	// A duplicate-only ZADD changes nothing, so it must not bump the key's
	// version and invalidate a WATCH.
	if !changed {
		return 0, nil
	}

	s.putEntryLocked(key, entry)

	return added, nil
}

// ZScore return the member's score at key, return false if the key is missing
func (s *Store) ZScore(key string, member string) (float64, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.liveEntryLocked(key)
	if !exists {
		return 0, false, nil
	}
	if entry.Type != SortedSetValue {
		return 0, false, ErrWrongType
	}

	score, found := entry.SortedSet.valueMap[member]
	return score, found, nil
}

// ZCard return the member count at the key, return 0 if the key is missing
func (s *Store) ZCard(key string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.liveEntryLocked(key)
	if !exists {
		return 0, nil
	}
	if entry.Type != SortedSetValue {
		return 0, ErrWrongType
	}

	return len(entry.SortedSet.valueMap), nil
}
