package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Campaign directory layout (all under <out_dir>/<mode>/<campaign>/):
//
//	manifest.json   written once when the campaign is created; identity + environment pin
//	attempts.jsonl  append-only: session starts, trial attempt starts, campaign aborts
//	trials.jsonl    append-only: one terminal record per finished trial attempt
//	replays.jsonl   append-only: completed replay groups (policy per_accepted_set)
//	raw/<trial_id>/a<N>/*.json  raw controller responses and metadata rows of that attempt
//	.lock           held while a harness process works on the campaign
const (
	manifestFile = "manifest.json"
	attemptsFile = "attempts.jsonl"
	trialsFile   = "trials.jsonl"
	replaysFile  = "replays.jsonl"
	lockFile     = ".lock"
	rawDir       = "raw"
)

// Trial statuses. Only COMPLETED means the reduction produced a result record; the
// stop_reason inside it can still be a budget stop, ORIGINAL_NOT_REPRODUCED, etc. Every
// status is kept; nothing is deleted or overwritten.
const (
	StatusCompleted   = "COMPLETED"
	StatusInfraError  = "INFRA_ERROR"
	StatusInterrupted = "INTERRUPTED"
)

func campaignDir(c *Config) string { return filepath.Join(c.OutDir, c.Mode, c.Campaign) }

func attemptDir(dir, trialID string, attempt int) string {
	return filepath.Join(dir, rawDir, trialID, fmt.Sprintf("a%d", attempt))
}

// nextAttempt returns the number for a new attempt of a trial: one past both the last
// recorded trial_start and the highest raw attempt directory, so an attempt whose
// trial_start line was lost in a crash can never have its raw files overwritten.
func nextAttempt(dir, trialID string, lastStart int) int {
	n := lastStart
	entries, _ := os.ReadDir(filepath.Join(dir, rawDir, trialID))
	for _, e := range entries {
		var a int
		if _, err := fmt.Sscanf(e.Name(), "a%d", &a); err == nil && e.IsDir() {
			n = max(n, a)
		}
	}
	return n + 1
}

// appendJSONL appends one JSON line and fsyncs it. If a previous writer crashed in the
// middle of a line, a newline is inserted first so the damaged line stays isolated
// (readJSONL reports it) and never merges with the new record.
func appendJSONL(path string, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, st.Size()-1); err == nil && last[0] != '\n' {
			if _, err := f.Write([]byte{'\n'}); err != nil {
				return err
			}
		}
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// readJSONL calls fn for each well-formed line and returns how many lines were not valid
// JSON (e.g. a line torn by a crash). Callers decide whether that is fatal.
func readJSONL(path string, fn func([]byte) error) (corrupt int, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		line, rerr := r.ReadBytes('\n')
		line = bytes.TrimSpace(line)
		if len(line) > 0 {
			if !json.Valid(line) {
				corrupt++
			} else if err := fn(line); err != nil {
				return corrupt, err
			}
		}
		if rerr == io.EOF {
			return corrupt, nil
		}
		if rerr != nil {
			return corrupt, rerr
		}
	}
}

// writeFileAtomic writes data so that a reader sees either the old file or the complete
// new one, never a partial write.
func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func writeJSONAtomic(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(b, '\n'))
}

// AttemptEvent is a line of attempts.jsonl.
type AttemptEvent struct {
	Event   string    `json:"event"` // session_start | trial_start | campaign_abort | closing_check_failed
	TrialID string    `json:"trial_id,omitempty"`
	Attempt int       `json:"attempt,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	Session *Session  `json:"session,omitempty"`
	At      time.Time `json:"at"`
}

// Session records the operational context of one harness invocation.
type Session struct {
	BaseURL     string `json:"base_url"`
	Commit      string `json:"commit"`
	Dirty       bool   `json:"dirty"`
	StandDigest string `json:"stand_digest"`
	Provenance  string `json:"image_provenance"`
	RetryInfra  bool   `json:"retry_infra"`
	MaxTrials   int    `json:"max_trials,omitempty"`
	// Timeouts are operational (not part of the campaign identity) but they decide when a
	// run counts as RUN_WAIT_TIMEOUT, so every session records them; trial records do too.
	RunTimeoutSeconds    int `json:"run_timeout_seconds"`
	ReduceTimeoutSeconds int `json:"reduce_timeout_seconds"`
}

// trialState is the reconstructed history of one trial across sessions.
type trialState struct {
	started   map[int]bool         // attempt -> has a trial_start event
	records   map[int]*TrialRecord // attempt -> terminal record
	lastStart int
}

type campaignState struct {
	trials         map[string]*trialState
	replayGroups   map[string]*ReplayGroup
	corruptLines   map[string]int
	duplicateFinal []string // trial IDs with more than one COMPLETED record (must never happen)
}

func loadState(dir string) (*campaignState, error) {
	st := &campaignState{trials: map[string]*trialState{}, replayGroups: map[string]*ReplayGroup{}, corruptLines: map[string]int{}}
	get := func(id string) *trialState {
		t := st.trials[id]
		if t == nil {
			t = &trialState{started: map[int]bool{}, records: map[int]*TrialRecord{}}
			st.trials[id] = t
		}
		return t
	}
	n, err := readJSONL(filepath.Join(dir, attemptsFile), func(b []byte) error {
		var ev AttemptEvent
		if err := json.Unmarshal(b, &ev); err != nil {
			return err
		}
		if ev.Event == "trial_start" {
			t := get(ev.TrialID)
			t.started[ev.Attempt] = true
			t.lastStart = max(t.lastStart, ev.Attempt)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", attemptsFile, err)
	}
	st.corruptLines[attemptsFile] = n
	n, err = readJSONL(filepath.Join(dir, trialsFile), func(b []byte) error {
		var r TrialRecord
		if err := json.Unmarshal(b, &r); err != nil {
			return err
		}
		t := get(r.TrialID)
		if prev, ok := t.records[r.Attempt]; ok && prev != nil {
			return fmt.Errorf("trial %s attempt %d has two terminal records", r.TrialID, r.Attempt)
		}
		rec := r
		t.records[r.Attempt] = &rec
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", trialsFile, err)
	}
	st.corruptLines[trialsFile] = n
	n, err = readJSONL(filepath.Join(dir, replaysFile), func(b []byte) error {
		var g ReplayGroup
		if err := json.Unmarshal(b, &g); err != nil {
			return err
		}
		if _, dup := st.replayGroups[g.GroupID]; dup {
			return fmt.Errorf("replay group %s recorded twice", g.GroupID)
		}
		gg := g
		st.replayGroups[g.GroupID] = &gg
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", replaysFile, err)
	}
	st.corruptLines[replaysFile] = n
	for id, t := range st.trials {
		completed := 0
		for _, r := range t.records {
			if r.Status == StatusCompleted {
				completed++
			}
		}
		if completed > 1 {
			st.duplicateFinal = append(st.duplicateFinal, id)
		}
	}
	return st, nil
}

// latest returns the status of the most recent attempt of a trial: its record's status,
// or INTERRUPTED when the attempt started but never wrote a record (process killed).
func (t *trialState) latest() (attempt int, status string) {
	if t == nil || t.lastStart == 0 {
		return 0, ""
	}
	if r := t.records[t.lastStart]; r != nil {
		return t.lastStart, r.Status
	}
	return t.lastStart, StatusInterrupted
}

// done reports whether a trial needs no further attempt. A COMPLETED trial is never
// repeated. INTERRUPTED attempts produced no result and are re-run as a new attempt (the
// old attempt's raw data stays). INFRA_ERROR is kept as the trial's result unless the
// operator explicitly asks to retry it (-retry-infra); even then the old record stays.
func (t *trialState) done(retryInfra bool) bool {
	if t == nil {
		return false
	}
	for _, r := range t.records {
		if r.Status == StatusCompleted {
			return true
		}
	}
	_, status := t.latest()
	switch status {
	case StatusInfraError:
		return !retryInfra
	default:
		return false
	}
}
