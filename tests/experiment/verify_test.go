package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func completedCampaign(t *testing.T) *setup {
	s := newSetup(t)
	if _, err := s.session(context.Background(), 0, false); err != nil {
		t.Fatal(err)
	}
	s.mustVerify()
	return s
}

func expectProblem(t *testing.T, dir, want string) {
	t.Helper()
	r, err := Verify(dir)
	if err != nil {
		if strings.Contains(err.Error(), want) {
			return
		}
		t.Fatalf("verify error %v, want problem containing %q", err, want)
	}
	for _, p := range r.Problems {
		if strings.Contains(p, want) {
			return
		}
	}
	t.Fatalf("no problem containing %q in %v", want, r.Problems)
}

func TestVerify_DetectsTampering(t *testing.T) {
	t.Run("duplicate completed record", func(t *testing.T) {
		s := completedCampaign(t)
		rec := s.records()[0]
		rec.Attempt = 2
		appendJSONL(filepath.Join(s.dir(), attemptsFile), AttemptEvent{Event: "trial_start", TrialID: rec.TrialID, Attempt: 2})
		appendJSONL(filepath.Join(s.dir(), trialsFile), rec)
		expectProblem(t, s.dir(), "more than one COMPLETED record")
	})
	t.Run("record without start", func(t *testing.T) {
		s := completedCampaign(t)
		rec := s.records()[0]
		rec.Attempt = 5
		appendJSONL(filepath.Join(s.dir(), trialsFile), rec)
		expectProblem(t, s.dir(), "record without a trial_start event")
	})
	t.Run("missing raw reduction", func(t *testing.T) {
		s := completedCampaign(t)
		r := s.records()[0]
		os.Remove(filepath.Join(attemptDir(s.dir(), r.TrialID, 1), "reduction.json"))
		expectProblem(t, s.dir(), "without raw reduction.json")
	})
	t.Run("edited manifest", func(t *testing.T) {
		s := completedCampaign(t)
		p := filepath.Join(s.dir(), manifestFile)
		var m map[string]any
		b, _ := os.ReadFile(p)
		json.Unmarshal(b, &m)
		m["identity"].(map[string]any)["trials"] = 1
		b, _ = json.Marshal(m)
		os.WriteFile(p, b, 0o644)
		expectProblem(t, s.dir(), "identity hash")
	})
	t.Run("torn line", func(t *testing.T) {
		s := completedCampaign(t)
		f, _ := os.OpenFile(filepath.Join(s.dir(), trialsFile), os.O_APPEND|os.O_WRONLY, 0o644)
		f.WriteString(`{"trial_id":"x",`)
		f.Close()
		expectProblem(t, s.dir(), "not valid JSON")
	})
	t.Run("inconsistent replay counts", func(t *testing.T) {
		s := completedCampaign(t)
		p := filepath.Join(s.dir(), trialsFile)
		b, _ := os.ReadFile(p)
		os.WriteFile(p, []byte(strings.Replace(string(b), `"original_failure":3`, `"original_failure":2`, 1)), 0o644)
		expectProblem(t, s.dir(), "replay counts are inconsistent")
	})
	t.Run("record not in plan", func(t *testing.T) {
		s := completedCampaign(t)
		rec := s.records()[0]
		rec.TrialID = "unit.ghost.ddmin.t01"
		appendJSONL(filepath.Join(s.dir(), attemptsFile), AttemptEvent{Event: "trial_start", TrialID: rec.TrialID, Attempt: 1})
		appendJSONL(filepath.Join(s.dir(), trialsFile), rec)
		expectProblem(t, s.dir(), "not in the campaign plan")
	})
}

func TestWriteCSV_NullIsEmptyNotZero(t *testing.T) {
	s := newSetup(t)
	s.fc.unconfirmed = true
	if _, err := s.session(context.Background(), 1, false); err != nil {
		t.Fatal(err)
	}
	path, _, err := WriteCSV(s.dir())
	if err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(path)
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	col := map[string]string{}
	for i, h := range rows[0] {
		col[h] = rows[1][i]
	}
	if col["final_actions"] != "" || col["reset_ms"] != "" || col["replay_total"] != "" {
		t.Fatalf("unmeasured values must be empty: final=%q reset=%q replay_total=%q", col["final_actions"], col["reset_ms"], col["replay_total"])
	}
	if col["confirmed"] != "false" || col["stop_reason"] != "ORIGINAL_NOT_REPRODUCED" {
		t.Fatalf("row %v", col)
	}
}
