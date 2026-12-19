package main

import (
	"math"
	"reflect"
	"testing"
	"time"
)

func TestStoreZAddAndZScore(t *testing.T) {
	s := NewStore()

	added, err := s.ZAdd("z",
		ScoredMember{Member: "a", Score: 1},
		ScoredMember{Member: "b", Score: 2},
		ScoredMember{Member: "a", Score: 3},
	)
	if err != nil {
		t.Fatalf("ZAdd returned error: %v", err)
	}
	if added != 2 {
		t.Fatalf("ZAdd added = %d, want 2", added)
	}

	checks := []struct {
		member string
		score  float64
		found  bool
	}{
		{"a", 3, true},
		{"b", 2, true},
		{"missing", 0, false},
	}
	for _, check := range checks {
		score, found, err := s.ZScore("z", check.member)
		if err != nil {
			t.Fatalf("ZScore(%q) returned error: %v", check.member, err)
		}
		if found != check.found {
			t.Fatalf("ZScore(%q) found = %v, want %v", check.member, found, check.found)
		}
		if check.found && score != check.score {
			t.Fatalf("ZScore(%q) = %v, want %v", check.member, score, check.score)
		}
	}

	added, err = s.ZAdd("z", ScoredMember{Member: "b", Score: 2.5})
	if err != nil {
		t.Fatalf("ZAdd update returned error: %v", err)
	}
	if added != 0 {
		t.Fatalf("ZAdd update added = %d, want 0", added)
	}

	score, found, err := s.ZScore("z", "b")
	if err != nil {
		t.Fatalf("ZScore after update returned error: %v", err)
	}
	if !found || score != 2.5 {
		t.Fatalf("ZScore after update = %v, %v; want 2.5, true", score, found)
	}
}

func TestStoreSortedSetOrdering(t *testing.T) {
	s := NewStore()

	_, err := s.ZAdd("z",
		ScoredMember{Member: "c", Score: 2},
		ScoredMember{Member: "a", Score: 1},
		ScoredMember{Member: "b", Score: 2},
		ScoredMember{Member: "d", Score: 1},
		ScoredMember{Member: "e", Score: 1},
		ScoredMember{Member: "high", Score: math.Inf(1)},
		ScoredMember{Member: "low", Score: math.Inf(-1)},
	)
	if err != nil {
		t.Fatalf("ZAdd returned error: %v", err)
	}

	want := []string{"low", "a", "d", "e", "b", "c", "high"}
	if got := s.data["z"].SortedSet.sortedMember; !reflect.DeepEqual(got, want) {
		t.Fatalf("sortedMember = %v, want %v", got, want)
	}

	if _, err := s.ZAdd("z", ScoredMember{Member: "a", Score: 2}); err != nil {
		t.Fatalf("ZAdd update returned error: %v", err)
	}
	want = []string{"low", "d", "e", "a", "b", "c", "high"}
	if got := s.data["z"].SortedSet.sortedMember; !reflect.DeepEqual(got, want) {
		t.Fatalf("sortedMember after update = %v, want %v", got, want)
	}

	if _, err := s.ZAdd("z", ScoredMember{Member: "c", Score: math.Inf(-1)}); err != nil {
		t.Fatalf("ZAdd -Inf update returned error: %v", err)
	}
	want = []string{"c", "low", "d", "e", "a", "b", "high"}
	if got := s.data["z"].SortedSet.sortedMember; !reflect.DeepEqual(got, want) {
		t.Fatalf("sortedMember after -Inf update = %v, want %v", got, want)
	}
}

func TestStoreZCard(t *testing.T) {
	s := NewStore()

	card, err := s.ZCard("missing")
	if err != nil {
		t.Fatalf("ZCard on missing key returned error: %v", err)
	}
	if card != 0 {
		t.Fatalf("ZCard on missing key = %d, want 0", card)
	}

	if _, err := s.ZAdd("z",
		ScoredMember{Member: "a", Score: 1},
		ScoredMember{Member: "b", Score: 2},
	); err != nil {
		t.Fatal(err)
	}
	card, err = s.ZCard("z")
	if err != nil {
		t.Fatalf("ZCard returned error: %v", err)
	}
	if card != 2 {
		t.Fatalf("ZCard = %d, want 2", card)
	}

	if _, err := s.ZAdd("z", ScoredMember{Member: "b", Score: 2}); err != nil {
		t.Fatal(err)
	}
	card, err = s.ZCard("z")
	if err != nil {
		t.Fatalf("ZCard after duplicate returned error: %v", err)
	}
	if card != 2 {
		t.Fatalf("ZCard after duplicate = %d, want 2", card)
	}
}

func TestStoreSortedSetWrongType(t *testing.T) {
	s := NewStore()
	s.Set("string", "value", time.Time{})

	if _, err := s.ZAdd("string", ScoredMember{Member: "a", Score: 1}); err != ErrWrongType {
		t.Fatalf("ZAdd on string error = %v, want %v", err, ErrWrongType)
	}
	if _, _, err := s.ZScore("string", "a"); err != ErrWrongType {
		t.Fatalf("ZScore on string error = %v, want %v", err, ErrWrongType)
	}
	if _, err := s.ZCard("string"); err != ErrWrongType {
		t.Fatalf("ZCard on string error = %v, want %v", err, ErrWrongType)
	}

	if _, err := s.RPush("list", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SAdd("set", "a"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"list", "set"} {
		if _, err := s.ZAdd(key, ScoredMember{Member: "a", Score: 1}); err != ErrWrongType {
			t.Fatalf("ZAdd on %s error = %v, want %v", key, err, ErrWrongType)
		}
		if _, _, err := s.ZScore(key, "a"); err != ErrWrongType {
			t.Fatalf("ZScore on %s error = %v, want %v", key, err, ErrWrongType)
		}
		if _, err := s.ZCard(key); err != ErrWrongType {
			t.Fatalf("ZCard on %s error = %v, want %v", key, err, ErrWrongType)
		}
	}

	if _, err := s.ZAdd("z", ScoredMember{Member: "a", Score: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RPush("z", "a"); err != ErrWrongType {
		t.Fatalf("RPush on sorted set error = %v, want %v", err, ErrWrongType)
	}
	if _, err := s.SAdd("z", "a"); err != ErrWrongType {
		t.Fatalf("SAdd on sorted set error = %v, want %v", err, ErrWrongType)
	}
	if _, err := s.Incr("z"); err != ErrWrongType {
		t.Fatalf("Incr on sorted set error = %v, want %v", err, ErrWrongType)
	}
	if _, ok := s.Get("z"); ok {
		t.Fatal("Get on sorted set returned a value")
	}
}

func TestStoreZAddReplacesExpiredKey(t *testing.T) {
	s := NewStore()
	s.Set("z", "old", past())

	added, err := s.ZAdd("z", ScoredMember{Member: "a", Score: 1})
	if err != nil {
		t.Fatalf("ZAdd returned error: %v", err)
	}
	if added != 1 {
		t.Fatalf("ZAdd added = %d, want 1", added)
	}

	score, found, err := s.ZScore("z", "a")
	if err != nil {
		t.Fatalf("ZScore returned error: %v", err)
	}
	if !found || score != 1 {
		t.Fatalf("ZScore = %v, %v; want 1, true", score, found)
	}

	if card, err := s.ZCard("z"); err != nil || card != 1 {
		t.Fatalf("ZCard = %d, %v; want 1, nil", card, err)
	}
}

func TestStoreSortedSetVersionLifecycle(t *testing.T) {
	expireZ := func(s *Store) {
		entry := s.data["z"]
		entry.ExpiresAt = past()
		s.data["z"] = entry
	}
	seedZ := func(t *testing.T, s *Store) {
		t.Helper()
		if _, err := s.ZAdd("z", ScoredMember{Member: "a", Score: 1}); err != nil {
			t.Fatalf("ZAdd seed returned error: %v", err)
		}
	}

	tests := []struct {
		name  string
		setup func(*testing.T, *Store)
		act   func(*testing.T, *Store)
		want  uint64
	}{
		{
			name: "ZAdd creates key",
			act: func(t *testing.T, s *Store) {
				if added, err := s.ZAdd("z", ScoredMember{Member: "a", Score: 1}); err != nil || added != 1 {
					t.Fatalf("ZAdd = %d, %v; want 1, nil", added, err)
				}
			},
			want: 1,
		},
		{
			name: "ZAdd batch with duplicate bumps once",
			act: func(t *testing.T, s *Store) {
				added, err := s.ZAdd("z",
					ScoredMember{Member: "a", Score: 1},
					ScoredMember{Member: "b", Score: 2},
					ScoredMember{Member: "a", Score: 3},
				)
				if err != nil || added != 2 {
					t.Fatalf("ZAdd = %d, %v; want 2, nil", added, err)
				}
			},
			want: 1,
		},
		{
			name:  "ZAdd score update bumps once",
			setup: seedZ,
			act: func(t *testing.T, s *Store) {
				if added, err := s.ZAdd("z", ScoredMember{Member: "a", Score: 2}); err != nil || added != 0 {
					t.Fatalf("ZAdd update = %d, %v; want 0, nil", added, err)
				}
			},
			want: 1,
		},
		{
			name:  "ZAdd same score does not bump",
			setup: seedZ,
			act: func(t *testing.T, s *Store) {
				if added, err := s.ZAdd("z", ScoredMember{Member: "a", Score: 1}); err != nil || added != 0 {
					t.Fatalf("ZAdd duplicate = %d, %v; want 0, nil", added, err)
				}
			},
			want: 0,
		},
		{
			name: "ZAdd wrong type does not bump",
			setup: func(_ *testing.T, s *Store) {
				s.Set("z", "value", time.Time{})
			},
			act: func(t *testing.T, s *Store) {
				if _, err := s.ZAdd("z", ScoredMember{Member: "a", Score: 1}); err != ErrWrongType {
					t.Fatalf("ZAdd error = %v, want %v", err, ErrWrongType)
				}
			},
			want: 0,
		},
		{
			name: "ZAdd replaces expired key with one bump",
			setup: func(_ *testing.T, s *Store) {
				s.Set("z", "old", past())
			},
			act: func(t *testing.T, s *Store) {
				if added, err := s.ZAdd("z", ScoredMember{Member: "a", Score: 1}); err != nil || added != 1 {
					t.Fatalf("ZAdd = %d, %v; want 1, nil", added, err)
				}
			},
			want: 1,
		},
		{
			name:  "ZScore live read does not bump",
			setup: seedZ,
			act: func(t *testing.T, s *Store) {
				if score, found, err := s.ZScore("z", "a"); err != nil || !found || score != 1 {
					t.Fatalf("ZScore = %v, %v, %v; want 1, true, nil", score, found, err)
				}
			},
			want: 0,
		},
		{
			name:  "ZScore missing member does not bump",
			setup: seedZ,
			act: func(t *testing.T, s *Store) {
				if _, found, err := s.ZScore("z", "missing"); err != nil || found {
					t.Fatalf("ZScore missing member = %v, %v; want false, nil", found, err)
				}
			},
			want: 0,
		},
		{
			name: "ZScore expired read bumps once",
			setup: func(t *testing.T, s *Store) {
				seedZ(t, s)
				expireZ(s)
			},
			act: func(t *testing.T, s *Store) {
				if score, found, err := s.ZScore("z", "a"); err != nil || found || score != 0 {
					t.Fatalf("ZScore expired = %v, %v, %v; want 0, false, nil", score, found, err)
				}
			},
			want: 1,
		},
		{
			name:  "ZCard live read does not bump",
			setup: seedZ,
			act: func(t *testing.T, s *Store) {
				if card, err := s.ZCard("z"); err != nil || card != 1 {
					t.Fatalf("ZCard = %d, %v; want 1, nil", card, err)
				}
			},
			want: 0,
		},
		{
			name: "ZCard expired read bumps once",
			setup: func(t *testing.T, s *Store) {
				seedZ(t, s)
				expireZ(s)
			},
			act: func(t *testing.T, s *Store) {
				if card, err := s.ZCard("z"); err != nil || card != 0 {
					t.Fatalf("ZCard expired = %d, %v; want 0, nil", card, err)
				}
			},
			want: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewStore()
			if tt.setup != nil {
				tt.setup(t, s)
			}
			before := s.versions["z"]
			tt.act(t, s)
			if got := s.versions["z"] - before; got != tt.want {
				t.Fatalf("version bump = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestExecuteSortedSetSequence(t *testing.T) {
	s := NewStore()
	steps := []struct {
		args []string
		want RESPValue
	}{
		{[]string{"ZADD", "z", "1", "a", "2", "b", "1.5", "c"}, IntegerValue(3)},
		{[]string{"ZCARD", "z"}, IntegerValue(3)},
		{[]string{"ZSCORE", "z", "a"}, Bulk("1")},
		{[]string{"ZSCORE", "z", "c"}, Bulk("1.5")},
		{[]string{"ZSCORE", "z", "missing"}, NullBulk()},
		{[]string{"ZSCORE", "missing", "a"}, NullBulk()},
		{[]string{"ZCARD", "missing"}, IntegerValue(0)},
		{[]string{"ZADD", "z", "3", "a"}, IntegerValue(0)},
		{[]string{"ZSCORE", "z", "a"}, Bulk("3")},
		{[]string{"ZADD", "z", "3", "a"}, IntegerValue(0)},
		{[]string{"ZADD", "z", "2", "b", "4", "d"}, IntegerValue(1)},
		{[]string{"ZSCORE", "z", "b"}, Bulk("2")},
		{[]string{"ZCARD", "z"}, IntegerValue(4)},
	}
	for i, step := range steps {
		if got := run(s, step.args); !reflect.DeepEqual(got, step.want) {
			t.Fatalf("step %d %v: got %+v, want %+v", i, step.args, got, step.want)
		}
	}
}

func TestExecuteSortedSetInfiniteScores(t *testing.T) {
	s := NewStore()

	if got := run(s, []string{"ZADD", "z", "inf", "a", "-inf", "b", "+inf", "c"}); !reflect.DeepEqual(got, IntegerValue(3)) {
		t.Fatalf("ZADD = %+v, want integer 3", got)
	}
	if got := run(s, []string{"ZSCORE", "z", "a"}); !reflect.DeepEqual(got, Bulk("inf")) {
		t.Fatalf("ZSCORE a = %+v, want bulk inf", got)
	}
	if got := run(s, []string{"ZSCORE", "z", "b"}); !reflect.DeepEqual(got, Bulk("-inf")) {
		t.Fatalf("ZSCORE b = %+v, want bulk -inf", got)
	}
	if got := run(s, []string{"ZSCORE", "z", "c"}); !reflect.DeepEqual(got, Bulk("inf")) {
		t.Fatalf("ZSCORE c = %+v, want bulk inf", got)
	}
}

func TestExecuteSortedSetInvalidScores(t *testing.T) {
	tests := []struct {
		name  string
		score string
	}{
		{"letters", "abc"},
		{"empty", ""},
		{"trailing junk", "1.2.3"},
		{"nan", "NaN"},
		{"nan lowercase", "nan"},
	}
	want := ErrorValue("ERR value is not a valid float")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewStore()
			if got := run(s, []string{"ZADD", "z", tt.score, "a"}); !reflect.DeepEqual(got, want) {
				t.Fatalf("ZADD = %+v, want %+v", got, want)
			}
			if got := run(s, []string{"ZCARD", "z"}); !reflect.DeepEqual(got, IntegerValue(0)) {
				t.Fatalf("ZCARD = %+v, want integer 0", got)
			}
		})
	}
}

func TestExecuteSortedSetZAddAllOrNothing(t *testing.T) {
	s := NewStore()
	if got := run(s, []string{"ZADD", "z", "1", "a"}); !reflect.DeepEqual(got, IntegerValue(1)) {
		t.Fatalf("ZADD seed = %+v, want integer 1", got)
	}
	before := s.versions["z"]

	got := run(s, []string{"ZADD", "z", "2", "b", "nope", "c"})
	if want := ErrorValue("ERR value is not a valid float"); !reflect.DeepEqual(got, want) {
		t.Fatalf("ZADD invalid = %+v, want %+v", got, want)
	}
	if s.versions["z"] != before {
		t.Fatalf("version changed on invalid score: %d -> %d", before, s.versions["z"])
	}
	if got := run(s, []string{"ZCARD", "z"}); !reflect.DeepEqual(got, IntegerValue(1)) {
		t.Fatalf("ZCARD after invalid = %+v, want integer 1", got)
	}
	if got := run(s, []string{"ZSCORE", "z", "b"}); !reflect.DeepEqual(got, NullBulk()) {
		t.Fatalf("ZSCORE b after invalid = %+v, want null", got)
	}
	if got := run(s, []string{"ZSCORE", "z", "a"}); !reflect.DeepEqual(got, Bulk("1")) {
		t.Fatalf("ZSCORE a after invalid = %+v, want bulk 1", got)
	}

	got = run(s, []string{"ZADD", "z", "2", "b", "3"})
	if want := ErrorValue("ERR syntax error"); !reflect.DeepEqual(got, want) {
		t.Fatalf("ZADD odd pairs = %+v, want %+v", got, want)
	}
	if s.versions["z"] != before {
		t.Fatalf("version changed on syntax error: %d -> %d", before, s.versions["z"])
	}
	if got := run(s, []string{"ZCARD", "z"}); !reflect.DeepEqual(got, IntegerValue(1)) {
		t.Fatalf("ZCARD after syntax error = %+v, want integer 1", got)
	}
}

func TestExecuteSortedSetWrongType(t *testing.T) {
	s := NewStore()
	run(s, []string{"SET", "string", "value"})

	want := ErrorValue("WRONGTYPE Operation against a key holding the wrong kind of value")
	for _, args := range [][]string{
		{"ZADD", "string", "1", "a"},
		{"ZSCORE", "string", "a"},
		{"ZCARD", "string"},
	} {
		if got := run(s, args); !reflect.DeepEqual(got, want) {
			t.Fatalf("%v: got %+v, want %+v", args, got, want)
		}
	}

	run(s, []string{"ZADD", "z", "1", "a"})
	for _, args := range [][]string{
		{"GET", "z"},
		{"RPUSH", "z", "x"},
		{"SADD", "z", "x"},
	} {
		if got := run(s, args); !reflect.DeepEqual(got, want) {
			t.Fatalf("%v: got %+v, want %+v", args, got, want)
		}
	}
}

func TestSessionSortedSetZAddOddPairsQueuesThenErrors(t *testing.T) {
	sess := NewSession(newTestServer(t))
	runSessionSteps(t, sess, []sessionStep{
		{[]string{"MULTI"}, Simple("OK")},
		{[]string{"ZADD", "z", "1", "a", "2"}, Simple("QUEUED")},
		{[]string{"ZADD", "z", "2", "b"}, Simple("QUEUED")},
		{[]string{"EXEC"}, ArrayValue(
			ErrorValue("ERR syntax error"),
			IntegerValue(1),
		)},
	})
}

func TestIntegrationSortedSets(t *testing.T) {
	c := dial(t, startServer(t))

	const wrongType = "-WRONGTYPE Operation against a key holding the wrong kind of value\r\n"
	const invalidFloat = "-ERR value is not a valid float\r\n"
	const syntaxError = "-ERR syntax error\r\n"

	steps := []struct {
		name string
		args []string
		want string
	}{
		{"ZADD creates sorted set", []string{"ZADD", "z", "1", "a", "2", "b", "1.5", "c"}, ":3\r\n"},
		{"ZCARD counts members", []string{"ZCARD", "z"}, ":3\r\n"},
		{"ZSCORE integral", []string{"ZSCORE", "z", "a"}, "$1\r\n1\r\n"},
		{"ZSCORE decimal", []string{"ZSCORE", "z", "c"}, "$3\r\n1.5\r\n"},
		{"ZSCORE missing member", []string{"ZSCORE", "z", "missing"}, "$-1\r\n"},
		{"ZSCORE missing key", []string{"ZSCORE", "missing", "a"}, "$-1\r\n"},
		{"ZCARD missing key", []string{"ZCARD", "missing"}, ":0\r\n"},
		{"ZADD updates existing member", []string{"ZADD", "z", "3", "a"}, ":0\r\n"},
		{"ZSCORE updated", []string{"ZSCORE", "z", "a"}, "$1\r\n3\r\n"},
		{"ZADD duplicate member in one command", []string{"ZADD", "zdup", "1", "m", "2", "m"}, ":1\r\n"},
		{"ZSCORE duplicate final score", []string{"ZSCORE", "zdup", "m"}, "$1\r\n2\r\n"},
		{"ZCARD duplicate single member", []string{"ZCARD", "zdup"}, ":1\r\n"},
		{"ZADD invalid score", []string{"ZADD", "z", "nope", "x"}, invalidFloat},
		{"ZADD invalid score leaves key untouched", []string{"ZSCORE", "z", "x"}, "$-1\r\n"},
		{"ZADD all-or-nothing on later bad score", []string{"ZADD", "z", "4", "x", "nope", "y"}, invalidFloat},
		{"ZADD first pair not applied", []string{"ZSCORE", "z", "x"}, "$-1\r\n"},
		{"ZADD odd pairs syntax error", []string{"ZADD", "z", "1", "a", "2"}, syntaxError},
		{"SET string", []string{"SET", "s", "v"}, "+OK\r\n"},
		{"ZADD wrong type", []string{"ZADD", "s", "1", "a"}, wrongType},
		{"ZSCORE wrong type", []string{"ZSCORE", "s", "a"}, wrongType},
		{"ZCARD wrong type", []string{"ZCARD", "s"}, wrongType},
		{"ZADD infinities", []string{"ZADD", "zi", "inf", "a", "-inf", "b"}, ":2\r\n"},
		{"ZSCORE infinity", []string{"ZSCORE", "zi", "a"}, "$3\r\ninf\r\n"},
		{"ZSCORE negative infinity", []string{"ZSCORE", "zi", "b"}, "$4\r\n-inf\r\n"},
	}

	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			if got := c.cmd(step.args...); got != step.want {
				t.Fatalf("got %q, want %q", got, step.want)
			}
		})
	}
}
