package main

import (
	"errors"
	"math"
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
	ExpiresAt time.Time
}

type Store struct {
	mu       sync.RWMutex
	data     map[string]Entry
	waiters  map[string][]*Waiter
	versions map[string]uint64 // per-key version
}

func NewStore() *Store {
	return &Store{
		data:     make(map[string]Entry),
		waiters:  make(map[string][]*Waiter),
		versions: make(map[string]uint64),
	}
}

// Set stores a string value, replacing any existing value and expiry.
func (s *Store) Set(key, value string, expiration time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.data[key] = Entry{
		Type:      StringValue,
		Value:     value,
		ExpiresAt: expiration,
	}
	s.versions[key]++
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

	entry, exists := s.data[key]
	if !exists {
		return "", false, nil
	}

	if s.isExpiredEntry(entry) {
		delete(s.data, key)
		s.versions[key]++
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

	if s.isExpiredLocked(key) {
		delete(s.data, key)
	} else if _, exists := s.data[key]; exists {
		return false
	}

	s.data[key] = Entry{
		Type:      StringValue,
		Value:     value,
		ExpiresAt: expiration,
	}
	s.versions[key]++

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

	if s.isExpiredLocked(key) {
		delete(s.data, key)
		s.versions[key]++
		return false
	}

	if _, exists := s.data[key]; !exists {
		return false
	}

	s.data[key] = Entry{
		Type:      StringValue,
		Value:     value,
		ExpiresAt: expiration,
	}
	s.versions[key]++

	return true
}

// RPush appends elements to a list, creating the list if necessary.
func (s *Store) RPush(key string, elements ...string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.data[key]

	if exists && s.isExpiredEntry(entry) {
		delete(s.data, key)
		exists = false
	}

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
		delete(s.data, key)
	} else {
		s.data[key] = entry
	}
	s.versions[key]++

	return length, nil
}

// LPush prepends elements to a list, creating the list if necessary
func (s *Store) LPush(key string, elements ...string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.data[key]

	if exists && s.isExpiredEntry(entry) {
		delete(s.data, key)
		exists = false
	}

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
		delete(s.data, key)
	} else {
		s.data[key] = entry
	}
	s.versions[key]++

	return length, nil
}

// LPop removes and returns up to count elements from the head of a list
func (s *Store) LPop(key string, count int) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.data[key]
	if !exists {
		return []string{}, nil
	}

	if s.isExpiredEntry(entry) {
		delete(s.data, key)
		s.versions[key]++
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
		delete(s.data, key)
		s.versions[key]++
		return []string{}, nil
	}

	popped := make([]string, n)
	copy(popped, entry.List[:n])

	entry.List = entry.List[n:]

	if len(entry.List) == 0 {
		delete(s.data, key)
	} else {
		s.data[key] = entry
	}
	s.versions[key]++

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

// WaitBLPop blocks until the waiter is served or the deadline passes
// Zero deadline means wait forever
func (s *Store) WaitBLPop(waiter *Waiter, deadline time.Time) (BLPopResult, bool) {
	if deadline.IsZero() {
		<-waiter.notify
		return waiter.result, true
	}

	remaining := time.Until(deadline)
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
		deadline = time.Now().Add(timeout)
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

	entry, exists := s.data[key]
	if !exists {
		return []string{}, nil
	}

	if s.isExpiredEntry(entry) {
		delete(s.data, key)
		s.versions[key]++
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

	entry, exists := s.data[key]
	if !exists {
		return 0, nil
	}

	if s.isExpiredEntry(entry) {
		delete(s.data, key)
		s.versions[key]++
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

	entry, exists := s.data[key]

	if !exists || s.isExpiredEntry(entry) {
		s.data[key] = Entry{
			Type:  StringValue,
			Value: "1",
		}
		s.versions[key]++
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
	s.data[key] = entry
	s.versions[key]++

	return value, nil
}

func (s *Store) isExpiredLocked(key string) bool {
	entry, exists := s.data[key]
	return exists && s.isExpiredEntry(entry)
}

func (s *Store) isExpiredEntry(entry Entry) bool {
	return !entry.ExpiresAt.IsZero() &&
		!time.Now().Before(entry.ExpiresAt)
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
		entry, exists := s.data[key]
		if !exists {
			continue
		}
		if s.isExpiredEntry(entry) {
			delete(s.data, key)
			s.versions[key]++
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
			delete(s.data, key)
		} else {
			s.data[key] = entry
		}
		s.versions[key]++
		return result, true, nil
	}
	return BLPopResult{}, false, nil
}

// expireLocked removes key when its entry has expired and bumps its version.
func (s *Store) expireLocked(key string) {
	if !s.isExpiredLocked(key) {
		return
	}
	delete(s.data, key)
	s.versions[key]++
}

// WatchVersions returns each key's current version, expiring stale entries first.
func (s *Store) WatchVersions(keys []string) map[string]uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := make(map[string]uint64, len(keys))
	for _, key := range keys {
		s.expireLocked(key)
		result[key] = s.versions[key]
	}
	return result
}

// SnapshotChanged reports whether any key in snapshot has changed since it was taken.
func (s *Store) SnapshotChanged(snapshot map[string]uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	for key, version := range snapshot {
		s.expireLocked(key)
		if version != s.versions[key] {
			return true
		}
	}

	return false
}
