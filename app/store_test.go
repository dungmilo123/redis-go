package main

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"
)

var (
	past   = func() time.Time { return time.Now().Add(-time.Hour) }
	future = func() time.Time { return time.Now().Add(time.Hour) }
)

// fakeClock is a manually advanced clock shared by tests. Tests move time by
// Advance instead of sleeping on the wall clock.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(1_700_000_000, 0)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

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

// Expiry must follow the store's injected clock: advancing it alone, with no
// wall-clock sleep, turns a live key into a missing one.
func TestStoreExpiryUsesInjectedClock(t *testing.T) {
	clock := newFakeClock()
	s := newStoreWithClock(clock.Now)

	s.Set("k", "v", s.Now().Add(time.Minute))
	if v, ok := s.Get("k"); !ok || v != "v" {
		t.Fatalf("Get before expiry = %q, %v; want v, true", v, ok)
	}

	clock.Advance(time.Minute)
	if _, ok := s.Get("k"); ok {
		t.Fatal("key still found after advancing past its TTL")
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

func TestStoreRPush(t *testing.T) {
	s := NewStore()

	length, err := s.RPush("list", "a", "b", "c")
	if err != nil {
		t.Fatalf("RPush returned error: %v", err)
	}
	if length != 3 {
		t.Fatalf("RPush length = %d, want 3", length)
	}

	length, err = s.RPush("list", "d", "e")
	if err != nil {
		t.Fatalf("RPush returned error: %v", err)
	}
	if length != 5 {
		t.Fatalf("RPush length = %d, want 5", length)
	}

	got, err := s.LRange("list", 0, -1)
	if err != nil {
		t.Fatalf("LRange returned error: %v", err)
	}

	want := []string{"a", "b", "c", "d", "e"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("LRange = %v, want %v", got, want)
	}
}

func TestStoreLRange(t *testing.T) {
	s := NewStore()

	_, err := s.RPush("list", "a", "b", "c", "d", "e")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		start int
		stop  int
		want  []string
	}{
		{
			name:  "entire list",
			start: 0,
			stop:  -1,
			want:  []string{"a", "b", "c", "d", "e"},
		},
		{
			name:  "negative range",
			start: -2,
			stop:  -1,
			want:  []string{"d", "e"},
		},
		{
			name:  "inclusive stop",
			start: 1,
			stop:  3,
			want:  []string{"b", "c", "d"},
		},
		{
			name:  "negative start beyond beginning",
			start: -10,
			stop:  1,
			want:  []string{"a", "b"},
		},
		{
			name:  "stop beyond end",
			start: 3,
			stop:  10,
			want:  []string{"d", "e"},
		},
		{
			name:  "start beyond end",
			start: 5,
			stop:  10,
			want:  []string{},
		},
		{
			name:  "start greater than stop",
			start: 3,
			stop:  1,
			want:  []string{},
		},
		{
			name:  "range entirely before beginning",
			start: -10,
			stop:  -6,
			want:  []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.LRange("list", tt.start, tt.stop)
			if err != nil {
				t.Fatalf("LRange returned error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("LRange = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStoreListMissingKey(t *testing.T) {
	s := NewStore()

	got, err := s.LRange("missing", 0, -1)
	if err != nil {
		t.Fatalf("LRange returned error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("LRange = %v, want empty list", got)
	}
}

func TestStoreWrongType(t *testing.T) {
	s := NewStore()
	s.Set("string", "value", time.Time{})

	if _, err := s.RPush("string", "element"); err != ErrWrongType {
		t.Fatalf("RPush error = %v, want %v", err, ErrWrongType)
	}

	if _, err := s.LRange("string", 0, -1); err != ErrWrongType {
		t.Fatalf("LRange error = %v, want %v", err, ErrWrongType)
	}

	_, err := s.RPush("list", "element")
	if err != nil {
		t.Fatal(err)
	}

	if _, exists := s.Get("list"); exists {
		t.Fatal("Get should not return a list as a string")
	}

	if _, _, err := s.GetString("list"); err != ErrWrongType {
		t.Fatalf("GetString error = %v, want %v", err, ErrWrongType)
	}
}

func TestStoreSetOverwritesList(t *testing.T) {
	s := NewStore()

	_, err := s.RPush("key", "a", "b")
	if err != nil {
		t.Fatal(err)
	}

	s.Set("key", "string value", time.Time{})

	got, exists := s.Get("key")
	if !exists || got != "string value" {
		t.Fatalf("Get = %q, %v; want string value, true", got, exists)
	}

	if _, err := s.LRange("key", 0, -1); err != ErrWrongType {
		t.Fatalf("LRange error = %v, want %v", err, ErrWrongType)
	}
}

func TestStoreListExpiry(t *testing.T) {
	s := NewStore()

	s.Set("expired", "old", past())

	length, err := s.RPush("expired", "new")
	if err != nil {
		t.Fatal(err)
	}
	if length != 1 {
		t.Fatalf("RPush length = %d, want 1", length)
	}

	got, err := s.LRange("expired", 0, -1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"new"}) {
		t.Fatalf("LRange = %v, want [new]", got)
	}
}

func TestStoreConcurrentRPush(t *testing.T) {
	s := NewStore()

	const goroutines = 8
	const elementsPerGoroutine = 100

	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < elementsPerGoroutine; j++ {
				if _, err := s.RPush("list", "x"); err != nil {
					t.Errorf("RPush returned error: %v", err)
					return
				}
			}
		}()
	}

	wg.Wait()

	got, err := s.LRange("list", 0, -1)
	if err != nil {
		t.Fatal(err)
	}

	want := goroutines * elementsPerGoroutine
	if len(got) != want {
		t.Fatalf("list length = %d, want %d", len(got), want)
	}
}

func TestStoreLRangeIntegerBoundaries(t *testing.T) {
	s := NewStore()
	_, err := s.RPush("k", "a", "b", "c")
	if err != nil {
		t.Fatal(err)
	}

	maxInt := int(^uint(0) >> 1)
	minInt := -maxInt - 1

	tests := []struct {
		name        string
		start, stop int
		want        []string
	}{
		{"minimum start", minInt, -1, []string{"a", "b", "c"}},
		{"maximum stop", 0, maxInt, []string{"a", "b", "c"}},
		{"minimum stop", 0, minInt, []string{}},
		{"maximum start", maxInt, -1, []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.LRange("k", tt.start, tt.stop)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStoreLPush(t *testing.T) {
	s := NewStore()

	length, err := s.LPush("list", "a", "b", "c")
	if err != nil {
		t.Fatal(err)
	}
	if length != 3 {
		t.Fatalf("LPush length = %d, want 3", length)
	}

	got, err := s.LRange("list", 0, -1)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"c", "b", "a"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("LRange = %v, want %v", got, want)
	}

	length, err = s.LPush("list", "x", "y")
	if err != nil {
		t.Fatal(err)
	}
	if length != 5 {
		t.Fatalf("LPush length = %d, want 5", length)
	}

	got, err = s.LRange("list", 0, -1)
	if err != nil {
		t.Fatal(err)
	}

	want = []string{"y", "x", "c", "b", "a"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("LRange = %v, want %v", got, want)
	}
}

func TestStoreLLen(t *testing.T) {
	s := NewStore()

	length, err := s.LLen("missing")
	if err != nil || length != 0 {
		t.Fatalf("LLen missing = %d, %v; want 0, nil", length, err)
	}

	_, err = s.RPush("list", "a", "b", "c")
	if err != nil {
		t.Fatal(err)
	}

	length, err = s.LLen("list")
	if err != nil || length != 3 {
		t.Fatalf("LLen = %d, %v; want 3, nil", length, err)
	}
}

func TestStoreLPushLLenWrongType(t *testing.T) {
	s := NewStore()
	s.Set("string", "value", time.Time{})

	if _, err := s.LPush("string", "a"); err != ErrWrongType {
		t.Fatalf("LPush error = %v, want %v", err, ErrWrongType)
	}

	if _, err := s.LLen("string"); err != ErrWrongType {
		t.Fatalf("LLen error = %v, want %v", err, ErrWrongType)
	}
}

func TestStoreLPop(t *testing.T) {
	tests := []struct {
		name       string
		initial    []string
		count      int
		wantPopped []string
		wantRemain []string
	}{
		{
			name:       "pop one element",
			initial:    []string{"a", "b", "c"},
			count:      1,
			wantPopped: []string{"a"},
			wantRemain: []string{"b", "c"},
		},
		{
			name:       "pop multiple elements",
			initial:    []string{"a", "b", "c", "d"},
			count:      2,
			wantPopped: []string{"a", "b"},
			wantRemain: []string{"c", "d"},
		},
		{
			name:       "pop more elements than list contains",
			initial:    []string{"a", "b"},
			count:      5,
			wantPopped: []string{"a", "b"},
			wantRemain: []string{},
		},
		{
			name:       "pop entire list",
			initial:    []string{"a"},
			count:      1,
			wantPopped: []string{"a"},
			wantRemain: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewStore()

			_, err := s.RPush("list", tt.initial...)
			if err != nil {
				t.Fatal(err)
			}

			got, err := s.LPop("list", tt.count)
			if err != nil {
				t.Fatalf("LPop returned error: %v", err)
			}

			if !reflect.DeepEqual(got, tt.wantPopped) {
				t.Errorf("LPop = %v, want %v", got, tt.wantPopped)
			}

			remaining, err := s.LRange("list", 0, -1)
			if err != nil {
				t.Fatalf("LRange returned error: %v", err)
			}

			if !reflect.DeepEqual(remaining, tt.wantRemain) {
				t.Errorf("remaining list = %v, want %v", remaining, tt.wantRemain)
			}
		})
	}
}

func TestStoreLPopMissingKey(t *testing.T) {
	s := NewStore()

	got, err := s.LPop("missing", 1)
	if err != nil {
		t.Fatalf("LPop returned error: %v", err)
	}

	if len(got) != 0 {
		t.Fatalf("LPop = %v, want empty result", got)
	}
}

func TestStoreLPopDeletesEmptyList(t *testing.T) {
	s := NewStore()

	_, err := s.RPush("list", "a")
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.LPop("list", 1)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("LPop = %v, want [a]", got)
	}

	length, err := s.LLen("list")
	if err != nil {
		t.Fatalf("LLen returned error: %v", err)
	}

	if length != 0 {
		t.Fatalf("LLen = %d, want 0", length)
	}

	// The key should behave as missing after the last element is popped.
	got, err = s.LRange("list", 0, -1)
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 0 {
		t.Fatalf("LRange = %v, want empty result", got)
	}
}

func TestStoreLPopInvalidCount(t *testing.T) {
	tests := []struct {
		name  string
		count int
	}{
		{name: "zero count", count: 0},
		{name: "negative count", count: -1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewStore()

			_, err := s.RPush("list", "a", "b", "c")
			if err != nil {
				t.Fatal(err)
			}

			got, err := s.LPop("list", tt.count)
			if err != nil {
				t.Fatalf("LPop returned error: %v", err)
			}

			if len(got) != 0 {
				t.Errorf("LPop = %v, want empty result", got)
			}

			remaining, err := s.LRange("list", 0, -1)
			if err != nil {
				t.Fatal(err)
			}

			want := []string{"a", "b", "c"}
			if !reflect.DeepEqual(remaining, want) {
				t.Errorf("list after invalid count = %v, want %v", remaining, want)
			}
		})
	}
}

func TestStoreLPopWrongType(t *testing.T) {
	s := NewStore()
	s.Set("string", "value", time.Time{})

	_, err := s.LPop("string", 1)
	if err != ErrWrongType {
		t.Fatalf("LPop error = %v, want %v", err, ErrWrongType)
	}
}

func TestStoreLPopExpiredKey(t *testing.T) {
	s := NewStore()
	s.Set("expired", "value", past())

	got, err := s.LPop("expired", 1)
	if err != nil {
		t.Fatalf("LPop returned error: %v", err)
	}

	if len(got) != 0 {
		t.Fatalf("LPop = %v, want empty result", got)
	}
}

func TestStoreIncrMissingKey(t *testing.T) {
	s := NewStore()

	got, err := s.Incr("counter")
	if err != nil {
		t.Fatalf("Incr returned error: %v", err)
	}
	if got != 1 {
		t.Fatalf("Incr = %d, want 1", got)
	}

	value, exists := s.Get("counter")
	if !exists || value != "1" {
		t.Fatalf("Get = %q, %v; want 1, true", value, exists)
	}
}

func TestStoreIncrExistingValue(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int64
	}{
		{"zero", "0", 1},
		{"positive", "41", 42},
		{"negative", "-10", -9},
		{"negative one", "-1", 0},
		{"maximum minus one", "9223372036854775806", math.MaxInt64},
		{"minimum integer", "-9223372036854775808", math.MinInt64 + 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewStore()
			s.Set("counter", tt.value, time.Time{})

			got, err := s.Incr("counter")
			if err != nil {
				t.Fatalf("Incr returned error: %v", err)
			}

			if got != tt.want {
				t.Fatalf("Incr = %d, want %d", got, tt.want)
			}

			value, exists := s.Get("counter")
			want := strconv.FormatInt(tt.want, 10)

			if !exists || value != want {
				t.Fatalf("Get = %q, %v; want %q, true", value, exists, want)
			}
		})
	}
}

func TestStoreIncrInvalidValue(t *testing.T) {
	tests := []struct {
		name  string
		value string
	}{
		{"alphabetic", "hello"},
		{"decimal", "1.5"},
		{"empty", ""},
		{"positive overflow", "9223372036854775808"},
		{"negative overflow", "-9223372036854775809"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewStore()
			s.Set("counter", tt.value, time.Time{})

			_, err := s.Incr("counter")
			if err != ErrNotIntegerOrOutOfRange {
				t.Fatalf("Incr error = %v, want %v",
					err, ErrNotIntegerOrOutOfRange)
			}

			// A failed increment must not modify the stored value.
			got, exists := s.Get("counter")
			if !exists || got != tt.value {
				t.Fatalf("value after failed Incr = %q, %v; want %q, true",
					got, exists, tt.value)
			}
		})
	}
}

func TestStoreIncrOverflow(t *testing.T) {
	s := NewStore()
	s.Set("counter", strconv.FormatInt(math.MaxInt64, 10), time.Time{})

	_, err := s.Incr("counter")
	if err != ErrNotIntegerOrOutOfRange {
		t.Fatalf("Incr error = %v, want %v",
			err, ErrNotIntegerOrOutOfRange)
	}

	got, exists := s.Get("counter")
	want := strconv.FormatInt(math.MaxInt64, 10)

	if !exists || got != want {
		t.Fatalf("value after overflow = %q, %v; want %q, true",
			got, exists, want)
	}
}

func TestStoreIncrWrongType(t *testing.T) {
	s := NewStore()

	_, err := s.RPush("list", "a", "b")
	if err != nil {
		t.Fatal(err)
	}

	_, err = s.Incr("list")
	if err != ErrWrongType {
		t.Fatalf("Incr error = %v, want %v", err, ErrWrongType)
	}
}

func TestStoreIncrExpiredKey(t *testing.T) {
	s := NewStore()
	s.Set("counter", "100", past())

	got, err := s.Incr("counter")
	if err != nil {
		t.Fatalf("Incr returned error: %v", err)
	}

	if got != 1 {
		t.Fatalf("Incr = %d, want 1", got)
	}

	value, exists := s.Get("counter")
	if !exists || value != "1" {
		t.Fatalf("Get = %q, %v; want 1, true", value, exists)
	}
}

func TestStoreIncrPreservesExpiry(t *testing.T) {
	s := NewStore()

	expiration := future()
	s.Set("counter", "10", expiration)

	got, err := s.Incr("counter")
	if err != nil {
		t.Fatalf("Incr returned error: %v", err)
	}
	if got != 11 {
		t.Fatalf("Incr = %d, want 11", got)
	}

	entry, exists := s.data["counter"]
	if !exists {
		t.Fatal("counter key disappeared")
	}

	if !entry.ExpiresAt.Equal(expiration) {
		t.Fatalf("ExpiresAt = %v, want %v", entry.ExpiresAt, expiration)
	}
}

func TestStoreConcurrentIncr(t *testing.T) {
	s := NewStore()

	const goroutines = 16
	const incrementsPerGoroutine = 1000

	var wg sync.WaitGroup

	for i := 0; i < goroutines; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for j := 0; j < incrementsPerGoroutine; j++ {
				if _, err := s.Incr("counter"); err != nil {
					t.Errorf("Incr returned error: %v", err)
					return
				}
			}
		}()
	}

	wg.Wait()

	got, exists := s.Get("counter")
	want := strconv.FormatInt(
		int64(goroutines*incrementsPerGoroutine),
		10,
	)

	if !exists || got != want {
		t.Fatalf("counter = %q, %v; want %q, true", got, exists, want)
	}
}

func TestStoreSAdd(t *testing.T) {
	s := NewStore()

	added, err := s.SAdd("set", "a", "b", "a")
	if err != nil {
		t.Fatalf("SAdd returned error: %v", err)
	}
	if added != 2 {
		t.Fatalf("SAdd added = %d, want 2", added)
	}

	added, err = s.SAdd("set", "b", "c")
	if err != nil {
		t.Fatalf("SAdd returned error: %v", err)
	}
	if added != 1 {
		t.Fatalf("SAdd added = %d, want 1", added)
	}

	for _, member := range []string{"a", "b", "c"} {
		found, err := s.SIsMember("set", member)
		if err != nil {
			t.Fatalf("SIsMember(%q) returned error: %v", member, err)
		}
		if !found {
			t.Fatalf("SIsMember(%q) = false, want true", member)
		}
	}
}

// A write over a stale key replaces the whole entry: members of the expired
// value do not survive into the new set.
func TestStoreSAddReplacesExpiredKey(t *testing.T) {
	s := NewStore()
	s.Set("set", "old", past())

	added, err := s.SAdd("set", "a")
	if err != nil {
		t.Fatalf("SAdd returned error: %v", err)
	}
	if added != 1 {
		t.Fatalf("SAdd added = %d, want 1", added)
	}

	if found, err := s.SIsMember("set", "old"); err != nil || found {
		t.Fatalf("SIsMember(stale member) = %v, %v; want false, nil", found, err)
	}
}

func TestStoreSIsMember(t *testing.T) {
	s := NewStore()

	found, err := s.SIsMember("missing", "a")
	if err != nil {
		t.Fatalf("SIsMember on missing key returned error: %v", err)
	}
	if found {
		t.Fatal("SIsMember on missing key = true, want false")
	}

	if _, err := s.SAdd("set", "a"); err != nil {
		t.Fatal(err)
	}

	found, err = s.SIsMember("set", "a")
	if err != nil {
		t.Fatalf("SIsMember returned error: %v", err)
	}
	if !found {
		t.Fatal("SIsMember on present member = false, want true")
	}

	found, err = s.SIsMember("set", "z")
	if err != nil {
		t.Fatalf("SIsMember returned error: %v", err)
	}
	if found {
		t.Fatal("SIsMember on absent member = true, want false")
	}
}

func TestStoreSRem(t *testing.T) {
	s := NewStore()

	removed, err := s.SRem("missing", "a")
	if err != nil {
		t.Fatalf("SRem on missing key returned error: %v", err)
	}
	if removed != 0 {
		t.Fatalf("SRem on missing key = %d, want 0", removed)
	}

	if _, err := s.SAdd("set", "a", "b", "c"); err != nil {
		t.Fatal(err)
	}

	removed, err = s.SRem("set", "b", "z")
	if err != nil {
		t.Fatalf("SRem returned error: %v", err)
	}
	if removed != 1 {
		t.Fatalf("SRem removed = %d, want 1", removed)
	}

	found, err := s.SIsMember("set", "b")
	if err != nil {
		t.Fatalf("SIsMember returned error: %v", err)
	}
	if found {
		t.Fatal("removed member still present")
	}

	for _, member := range []string{"a", "c"} {
		found, err := s.SIsMember("set", member)
		if err != nil {
			t.Fatalf("SIsMember(%q) returned error: %v", member, err)
		}
		if !found {
			t.Fatalf("SIsMember(%q) = false, want true", member)
		}
	}
}

func TestStoreSRemDeletesEmptySet(t *testing.T) {
	s := NewStore()
	if _, err := s.SAdd("set", "a", "b"); err != nil {
		t.Fatal(err)
	}

	removed, err := s.SRem("set", "a", "b")
	if err != nil {
		t.Fatalf("SRem returned error: %v", err)
	}
	if removed != 2 {
		t.Fatalf("SRem removed = %d, want 2", removed)
	}
	if _, exists := s.data["set"]; exists {
		t.Fatal("empty set key kept")
	}

	// Deleting the emptied key frees the name for another type.
	if _, err := s.RPush("set", "x"); err != nil {
		t.Fatalf("RPush after set deletion returned error: %v", err)
	}
}

func TestStoreSMembers(t *testing.T) {
	s := NewStore()

	members, err := s.SMembers("missing")
	if err != nil {
		t.Fatalf("SMembers on missing key returned error: %v", err)
	}
	if len(members) != 0 {
		t.Fatalf("SMembers on missing key = %v, want empty", members)
	}

	if _, err := s.SAdd("set", "a", "b", "c"); err != nil {
		t.Fatal(err)
	}

	members, err = s.SMembers("set")
	if err != nil {
		t.Fatalf("SMembers returned error: %v", err)
	}
	sort.Strings(members)
	if want := []string{"a", "b", "c"}; !reflect.DeepEqual(members, want) {
		t.Fatalf("SMembers = %v, want %v", members, want)
	}

	if _, err := s.SRem("set", "b"); err != nil {
		t.Fatal(err)
	}

	members, err = s.SMembers("set")
	if err != nil {
		t.Fatalf("SMembers returned error: %v", err)
	}
	sort.Strings(members)
	if want := []string{"a", "c"}; !reflect.DeepEqual(members, want) {
		t.Fatalf("SMembers after SRem = %v, want %v", members, want)
	}
}

func TestStoreSCard(t *testing.T) {
	s := NewStore()

	card, err := s.SCard("missing")
	if err != nil {
		t.Fatalf("SCard on missing key returned error: %v", err)
	}
	if card != 0 {
		t.Fatalf("SCard on missing key = %d, want 0", card)
	}

	if _, err := s.SAdd("set", "a", "b", "c"); err != nil {
		t.Fatal(err)
	}

	card, err = s.SCard("set")
	if err != nil {
		t.Fatalf("SCard returned error: %v", err)
	}
	if card != 3 {
		t.Fatalf("SCard = %d, want 3", card)
	}

	if _, err := s.SAdd("set", "a"); err != nil {
		t.Fatal(err)
	}
	if card, _ := s.SCard("set"); card != 3 {
		t.Fatalf("SCard after duplicate SAdd = %d, want 3", card)
	}

	if _, err := s.SRem("set", "a", "b"); err != nil {
		t.Fatal(err)
	}
	if card, _ := s.SCard("set"); card != 1 {
		t.Fatalf("SCard after SRem = %d, want 1", card)
	}
}

func TestStoreSetWrongType(t *testing.T) {
	s := NewStore()
	s.Set("string", "value", time.Time{})

	if _, err := s.SAdd("string", "a"); err != ErrWrongType {
		t.Fatalf("SAdd error = %v, want %v", err, ErrWrongType)
	}
	if _, err := s.SIsMember("string", "a"); err != ErrWrongType {
		t.Fatalf("SIsMember error = %v, want %v", err, ErrWrongType)
	}
	if _, err := s.SRem("string", "a"); err != ErrWrongType {
		t.Fatalf("SRem error = %v, want %v", err, ErrWrongType)
	}
	if _, err := s.SMembers("string"); err != ErrWrongType {
		t.Fatalf("SMembers error = %v, want %v", err, ErrWrongType)
	}
	if _, err := s.SCard("string"); err != ErrWrongType {
		t.Fatalf("SCard error = %v, want %v", err, ErrWrongType)
	}

	if _, err := s.RPush("list", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SAdd("list", "a"); err != ErrWrongType {
		t.Fatalf("SAdd on list error = %v, want %v", err, ErrWrongType)
	}
}

// TestStoreVersionLifecycle pins the entry-lifecycle invariant: one mutation
// bumps the key version exactly once, lazy expiry bumps exactly once, and a
// read that does not expire never bumps.
func TestStoreVersionLifecycle(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*Store)
		act   func(*testing.T, *Store)
		want  uint64
	}{
		// A successful mutation bumps exactly once.
		{
			name: "Set creates key",
			act:  func(_ *testing.T, s *Store) { s.Set("k", "v", time.Time{}) },
			want: 1,
		},
		{
			name:  "Set overwrites live key",
			setup: func(s *Store) { s.Set("k", "a", time.Time{}) },
			act:   func(_ *testing.T, s *Store) { s.Set("k", "b", time.Time{}) },
			want:  1,
		},
		{
			name: "SetIfAbsent creates key",
			act: func(_ *testing.T, s *Store) {
				s.SetIfAbsent("k", "v", time.Time{})
			},
			want: 1,
		},
		{
			name:  "SetIfAbsent replaces expired key",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act: func(_ *testing.T, s *Store) {
				s.SetIfAbsent("k", "new", time.Time{})
			},
			want: 1,
		},
		{
			name: "SetIfPresent overwrites live key",
			setup: func(s *Store) {
				s.Set("k", "old", time.Time{})
			},
			act: func(_ *testing.T, s *Store) {
				s.SetIfPresent("k", "new", time.Time{})
			},
			want: 1,
		},
		{
			name:  "SetIfPresent expires stale key",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act: func(_ *testing.T, s *Store) {
				s.SetIfPresent("k", "new", time.Time{})
			},
			want: 1,
		},
		{
			name: "RPush creates list",
			act:  func(_ *testing.T, s *Store) { s.RPush("k", "a") },
			want: 1,
		},
		{
			name:  "RPush appends to live list",
			setup: func(s *Store) { s.RPush("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.RPush("k", "b") },
			want:  1,
		},
		{
			name:  "RPush replaces expired entry",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.RPush("k", "a") },
			want:  1,
		},
		{
			name: "LPush creates list",
			act:  func(_ *testing.T, s *Store) { s.LPush("k", "a") },
			want: 1,
		},
		{
			name:  "LPop pops one element",
			setup: func(s *Store) { s.RPush("k", "a", "b") },
			act:   func(_ *testing.T, s *Store) { s.LPop("k", 1) },
			want:  1,
		},
		{
			name:  "LPop deletes emptied list",
			setup: func(s *Store) { s.RPush("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.LPop("k", 1) },
			want:  1,
		},
		{
			name:  "LPop expires stale key",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.LPop("k", 1) },
			want:  1,
		},
		{
			name: "Incr creates key",
			act:  func(_ *testing.T, s *Store) { s.Incr("k") },
			want: 1,
		},
		{
			name:  "Incr increments live value",
			setup: func(s *Store) { s.Set("k", "1", time.Time{}) },
			act:   func(_ *testing.T, s *Store) { s.Incr("k") },
			want:  1,
		},
		{
			name:  "Incr replaces expired value",
			setup: func(s *Store) { s.Set("k", "1", past()) },
			act:   func(_ *testing.T, s *Store) { s.Incr("k") },
			want:  1,
		},
		{
			name: "SAdd creates set",
			act:  func(_ *testing.T, s *Store) { s.SAdd("k", "a") },
			want: 1,
		},
		{
			name:  "SAdd adds member to live set",
			setup: func(s *Store) { s.SAdd("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.SAdd("k", "b") },
			want:  1,
		},
		{
			name:  "SAdd replaces expired entry",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.SAdd("k", "a") },
			want:  1,
		},
		{
			name:  "SRem removes member",
			setup: func(s *Store) { s.SAdd("k", "a", "b") },
			act:   func(_ *testing.T, s *Store) { s.SRem("k", "a") },
			want:  1,
		},
		{
			name:  "SRem deletes emptied set",
			setup: func(s *Store) { s.SAdd("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.SRem("k", "a") },
			want:  1,
		},
		{
			name:  "SRem expires stale key",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.SRem("k", "a") },
			want:  1,
		},
		{
			name:  "TryBLPop deletes emptied list",
			setup: func(s *Store) { s.RPush("k", "a") },
			act: func(t *testing.T, s *Store) {
				result, found, err := s.TryBLPop([]string{"k"})
				if err != nil || !found || result.Value != "a" {
					t.Fatalf("TryBLPop = %+v, %v, %v", result, found, err)
				}
				if _, exists := s.data["k"]; exists {
					t.Fatal("empty list key kept")
				}
			},
			want: 1,
		},
		{
			name:  "TryBLPop expires stale key",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.TryBLPop([]string{"k"}) },
			want:  1,
		},

		// Lazy expiry bumps once through every reader.
		{
			name:  "GetString expiry bumps",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.GetString("k") },
			want:  1,
		},
		{
			name:  "Get expiry bumps",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.Get("k") },
			want:  1,
		},
		{
			name:  "LRange expiry bumps",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.LRange("k", 0, -1) },
			want:  1,
		},
		{
			name:  "LLen expiry bumps",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.LLen("k") },
			want:  1,
		},
		{
			name:  "SIsMember expiry bumps",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.SIsMember("k", "a") },
			want:  1,
		},
		{
			name:  "SMembers expiry bumps",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.SMembers("k") },
			want:  1,
		},
		{
			name:  "SCard expiry bumps",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act:   func(_ *testing.T, s *Store) { s.SCard("k") },
			want:  1,
		},
		{
			name:  "WatchVersions expiry bumps",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act: func(_ *testing.T, s *Store) {
				s.WatchVersions([]string{"k"})
			},
			want: 1,
		},
		{
			name:  "SnapshotChanged expiry bumps",
			setup: func(s *Store) { s.Set("k", "old", past()) },
			act: func(t *testing.T, s *Store) {
				snapshot := map[string]uint64{"k": s.versions["k"]}
				if !s.SnapshotChanged(snapshot) {
					t.Fatal("expired key reported unchanged")
				}
			},
			want: 1,
		},

		// A read that does not expire never bumps.
		{
			name:  "GetString live read does not bump",
			setup: func(s *Store) { s.Set("k", "v", time.Time{}) },
			act:   func(_ *testing.T, s *Store) { s.GetString("k") },
			want:  0,
		},
		{
			name:  "LRange live read does not bump",
			setup: func(s *Store) { s.RPush("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.LRange("k", 0, -1) },
			want:  0,
		},
		{
			name:  "LLen live read does not bump",
			setup: func(s *Store) { s.RPush("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.LLen("k") },
			want:  0,
		},
		{
			name:  "SIsMember live read does not bump",
			setup: func(s *Store) { s.SAdd("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.SIsMember("k", "a") },
			want:  0,
		},
		{
			name:  "SMembers live read does not bump",
			setup: func(s *Store) { s.SAdd("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.SMembers("k") },
			want:  0,
		},
		{
			name:  "SCard live read does not bump",
			setup: func(s *Store) { s.SAdd("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.SCard("k") },
			want:  0,
		},
		{
			name:  "WatchVersions live read does not bump",
			setup: func(s *Store) { s.Set("k", "v", time.Time{}) },
			act: func(_ *testing.T, s *Store) {
				s.WatchVersions([]string{"k"})
			},
			want: 0,
		},
		{
			name:  "SnapshotChanged unchanged read does not bump",
			setup: func(s *Store) { s.Set("k", "v", time.Time{}) },
			act: func(t *testing.T, s *Store) {
				snapshot := map[string]uint64{"k": s.versions["k"]}
				if s.SnapshotChanged(snapshot) {
					t.Fatal("unchanged key reported changed")
				}
			},
			want: 0,
		},
		{
			name:  "SetIfAbsent rejects live key",
			setup: func(s *Store) { s.Set("k", "old", time.Time{}) },
			act: func(_ *testing.T, s *Store) {
				s.SetIfAbsent("k", "new", time.Time{})
			},
			want: 0,
		},
		{
			name: "SetIfPresent rejects missing key",
			act: func(_ *testing.T, s *Store) {
				s.SetIfPresent("k", "new", time.Time{})
			},
			want: 0,
		},
		{
			name:  "LPop invalid count does not bump",
			setup: func(s *Store) { s.RPush("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.LPop("k", 0) },
			want:  0,
		},
		{
			name:  "SAdd duplicate-only does not bump",
			setup: func(s *Store) { s.SAdd("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.SAdd("k", "a") },
			want:  0,
		},
		{
			name:  "SRem missing member does not bump",
			setup: func(s *Store) { s.SAdd("k", "a") },
			act:   func(_ *testing.T, s *Store) { s.SRem("k", "z") },
			want:  0,
		},
		{
			name:  "SAdd wrong type rejection does not bump",
			setup: func(s *Store) { s.Set("k", "v", time.Time{}) },
			act: func(t *testing.T, s *Store) {
				if _, err := s.SAdd("k", "a"); err != ErrWrongType {
					t.Fatalf("SAdd error = %v, want %v", err, ErrWrongType)
				}
			},
			want: 0,
		},
		{
			name: "missing key read does not bump",
			act:  func(_ *testing.T, s *Store) { s.GetString("k") },
			want: 0,
		},
		{
			name:  "wrong type rejection does not bump",
			setup: func(s *Store) { s.Set("k", "v", time.Time{}) },
			act: func(t *testing.T, s *Store) {
				if _, err := s.RPush("k", "a"); err != ErrWrongType {
					t.Fatalf("RPush error = %v, want %v", err, ErrWrongType)
				}
			},
			want: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewStore()
			if tt.setup != nil {
				tt.setup(s)
			}

			before := s.versions["k"]
			tt.act(t, s)

			if got := s.versions["k"] - before; got != tt.want {
				t.Fatalf("version bump = %d, want %d", got, tt.want)
			}
		})
	}
}

// TestStoreServedWaiterBumpsOnce pins that serving a blocked waiter does not
// add a second version bump for the same mutation.
func TestStoreServedWaiterBumpsOnce(t *testing.T) {
	s := NewStore()

	_, found, waiter, err := s.StartBLPop([]string{"k"})
	if err != nil {
		t.Fatalf("StartBLPop returned error: %v", err)
	}
	if found {
		t.Fatal("StartBLPop found an element on an empty store")
	}

	before := s.versions["k"]

	length, err := s.RPush("k", "a")
	if err != nil {
		t.Fatalf("RPush returned error: %v", err)
	}
	if length != 1 {
		t.Fatalf("RPush length = %d, want 1", length)
	}

	if waiter.state != waiterServed {
		t.Fatalf("waiter state = %d, want %d", waiter.state, waiterServed)
	}
	if waiter.result != (BLPopResult{Key: "k", Value: "a"}) {
		t.Fatalf("waiter result = %+v, want k a", waiter.result)
	}
	if got := s.versions["k"] - before; got != 1 {
		t.Fatalf("version bump = %d, want 1", got)
	}
	if _, exists := s.data["k"]; exists {
		t.Fatal("list served empty kept its key")
	}
}
