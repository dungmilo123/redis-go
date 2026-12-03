package main

import (
	"errors"
	"sync"
	"time"
)

type StoredValueType uint8

const (
	StringValue StoredValueType = iota
	ListValue
)

var ErrWrongType = errors.New(
	"WRONGTYPE Operation against a key holding the wrong kind of value",
)

type Entry struct {
	Type      StoredValueType
	Value     string
	List      []string
	ExpiresAt time.Time
}

type Store struct {
	mu   sync.RWMutex
	data map[string]Entry
}

func NewStore() *Store {
	return &Store{
		data: make(map[string]Entry),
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
	s.data[key] = entry

	return len(entry.List), nil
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

	// Prepends each argument individually
	// LPUSH k a b -> b a
	newList := make([]string, len(elements)+len(entry.List))

	for i, element := range elements {
		newList[len(elements)-1-i] = element
	}

	copy(newList[len(elements):], entry.List)

	entry.List = newList
	s.data[key] = entry

	return len(entry.List), nil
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

	return popped, nil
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
		return 0, nil
	}

	if entry.Type != ListValue {
		return 0, ErrWrongType
	}

	return len(entry.List), nil

}

func (s *Store) isExpiredLocked(key string) bool {
	entry, exists := s.data[key]
	return exists && s.isExpiredEntry(entry)
}

func (s *Store) isExpiredEntry(entry Entry) bool {
	return !entry.ExpiresAt.IsZero() &&
		!time.Now().Before(entry.ExpiresAt)
}
