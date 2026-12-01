package main

import (
	"sync"
	"time"
)

type Entry struct {
	Value     string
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

func (s *Store) Set(key, value string, expiration time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.data[key] = Entry{
		Value:     value,
		ExpiresAt: expiration,
	}
}

func (s *Store) Get(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.data[key]
	if !exists {
		return "", false
	}
	if !entry.ExpiresAt.IsZero() && !time.Now().Before(entry.ExpiresAt) {
		delete(s.data, key)
		return "", false
	}

	return entry.Value, true
}

func (s *Store) SetIfAbsent(key, value string, expiration time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.isExpiredLocked(key) {
		delete(s.data, key)
	} else if _, exists := s.data[key]; exists {
		return false
	}

	s.data[key] = Entry{
		Value:     value,
		ExpiresAt: expiration,
	}

	return true
}

func (s *Store) SetIfPresent(key, value string, expiration time.Time) bool {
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
		Value:     value,
		ExpiresAt: expiration,
	}

	return true
}

func (s *Store) isExpiredLocked(key string) bool {
	entry, exists := s.data[key]
	if !exists {
		return false
	}

	return !entry.ExpiresAt.IsZero() && !time.Now().Before(entry.ExpiresAt)
}
