package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A crash in the middle of a line must not corrupt the next record.
func TestAppendJSONL_IsolatesTornLine(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.jsonl")
	appendJSONL(p, map[string]int{"a": 1})
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString(`{"a":2,"tor`) // simulated torn write, no newline
	f.Close()
	if err := appendJSONL(p, map[string]int{"a": 3}); err != nil {
		t.Fatal(err)
	}
	var got []string
	corrupt, err := readJSONL(p, func(b []byte) error { got = append(got, string(b)); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if corrupt != 1 || len(got) != 2 || got[0] != `{"a":1}` || got[1] != `{"a":3}` {
		t.Fatalf("corrupt=%d got=%v", corrupt, got)
	}
}

func TestReadJSONL_MissingFileIsEmpty(t *testing.T) {
	n, err := readJSONL(filepath.Join(t.TempDir(), "none.jsonl"), func([]byte) error { t.Fatal("no lines expected"); return nil })
	if n != 0 || err != nil {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestWriteFileAtomic_ReplacesWholeFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "f.json")
	if err := writeFileAtomic(p, []byte("one")); err != nil {
		t.Fatal(err)
	}
	writeFileAtomic(p, []byte("two"))
	b, _ := os.ReadFile(p)
	if string(b) != "two" {
		t.Fatalf("got %q", b)
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

// An attempt whose trial_start line was lost (torn write) must not reuse its number and
// overwrite its raw files.
func TestNextAttempt_SkipsExistingRawDirectories(t *testing.T) {
	dir := t.TempDir()
	if n := nextAttempt(dir, "t1", 0); n != 1 {
		t.Fatalf("first attempt %d", n)
	}
	os.MkdirAll(attemptDir(dir, "t1", 2), 0o755)
	if n := nextAttempt(dir, "t1", 1); n != 3 {
		t.Fatalf("got %d, want 3 (a2 exists on disk although only attempt 1 is logged)", n)
	}
	if n := nextAttempt(dir, "t1", 5); n != 6 {
		t.Fatalf("got %d, want 6", n)
	}
}

func TestTrialState_DoneRules(t *testing.T) {
	mk := func(statuses ...string) *trialState {
		ts := &trialState{started: map[int]bool{}, records: map[int]*TrialRecord{}}
		for i, s := range statuses {
			a := i + 1
			ts.started[a], ts.lastStart = true, a
			if s != "" {
				ts.records[a] = &TrialRecord{Attempt: a, Status: s}
			}
		}
		return ts
	}
	cases := []struct {
		name       string
		ts         *trialState
		retryInfra bool
		want       bool
	}{
		{"never started", nil, false, false},
		{"completed", mk(StatusCompleted), false, true},
		{"killed (start without record)", mk(""), false, false},
		{"explicit interrupted", mk(StatusInterrupted), false, false},
		{"infra error kept", mk(StatusInfraError), false, true},
		{"infra error retried on request", mk(StatusInfraError), true, false},
		{"completed after interrupted", mk(StatusInterrupted, StatusCompleted), true, true},
	}
	for _, tc := range cases {
		if got := tc.ts.done(tc.retryInfra); got != tc.want {
			t.Errorf("%s: done=%v, want %v", tc.name, got, tc.want)
		}
	}
}
