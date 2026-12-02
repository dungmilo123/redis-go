package main

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

var (
	past   = func() time.Time { return time.Now().Add(-time.Hour) }
	future = func() time.Time { return time.Now().Add(time.Hour) }
)

func TestStoreSetGet(t *testing.T) {
	s := NewStore()
	if _, ok := s.Get("missing"); ok {
		t.Fatal("missing key reported present")
	}
	s.Set("k", "v1", time.Time{})
	if v, ok := s.Get("k"); !ok || v != "v1" {
		t.Fatalf("Get = %q, %v", v, ok)
	}
	s.Set("k", "v2", time.Time{})
	if v, _ := s.Get("k"); v != "v2" {
		t.Fatalf("overwrite: Get = %q", v)
	}
}

func TestStoreExpiry(t *testing.T) {
	s := NewStore()
	s.Set("live", "v", future())
	s.Set("dead", "v", past())
	if _, ok := s.Get("live"); !ok {
		t.Error("unexpired key not found")
	}
	if _, ok := s.Get("dead"); ok {
		t.Error("expired key found")
	}
	if _, exists := s.data["dead"]; exists {
		t.Error("expired key not evicted on Get")
	}
	// Overwriting without expiry clears a previous expiry.
	s.Set("dead", "v2", time.Time{})
	if v, ok := s.Get("dead"); !ok || v != "v2" {
		t.Errorf("Get after overwrite = %q, %v", v, ok)
	}
}

func TestStoreSetIfAbsent(t *testing.T) {
	s := NewStore()
	if !s.SetIfAbsent("k", "a", time.Time{}) {
		t.Fatal("first SetIfAbsent should succeed")
	}
	if s.SetIfAbsent("k", "b", time.Time{}) {
		t.Fatal("second SetIfAbsent should fail")
	}
	if v, _ := s.Get("k"); v != "a" {
		t.Fatalf("value = %q, want a", v)
	}
	s.Set("old", "x", past())
	if !s.SetIfAbsent("old", "y", time.Time{}) {
		t.Fatal("SetIfAbsent over expired key should succeed")
	}
	if v, _ := s.Get("old"); v != "y" {
		t.Fatalf("value = %q, want y", v)
	}
}

func TestStoreSetIfPresent(t *testing.T) {
	s := NewStore()
	if s.SetIfPresent("k", "a", time.Time{}) {
		t.Fatal("SetIfPresent on missing key should fail")
	}
	s.Set("k", "a", time.Time{})
	if !s.SetIfPresent("k", "b", time.Time{}) {
		t.Fatal("SetIfPresent on existing key should succeed")
	}
	if v, _ := s.Get("k"); v != "b" {
		t.Fatalf("value = %q, want b", v)
	}
	s.Set("old", "x", past())
	if s.SetIfPresent("old", "y", time.Time{}) {
		t.Fatal("SetIfPresent on expired key should fail")
	}
	if _, ok := s.Get("old"); ok {
		t.Fatal("expired key resurrected")
	}
}

func TestStoreConcurrent(t *testing.T) {
	s := NewStore()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				k := fmt.Sprintf("k%d", j%10)
				s.Set(k, "v", time.Time{})
				s.Get(k)
				s.SetIfAbsent(k, "w", time.Time{})
				s.SetIfPresent(k, "z", time.Time{})
			}
		}(i)
	}
	wg.Wait()
}
