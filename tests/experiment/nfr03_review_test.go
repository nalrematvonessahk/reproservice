package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only STAND_BUSY is "busy". An FR07 refusal is also a 409: it must not be retried or
// recorded as contention.
func TestEnvironmentMismatchIsNotStandBusy(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		calls++
		writeJSON(w, 409, map[string]string{"code": "ENVIRONMENT_MISMATCH"})
	}))
	defer srv.Close()
	c := NewClient(srv.URL)
	_, err := c.CreateRun(context.Background(), "v", "k", []string{"a"})
	if calls != 1 || c.BusyRetries != 0 {
		t.Fatalf("calls %d, busy retries %d", calls, c.BusyRetries)
	}
	if _, cat := classifyError(context.Background(), err); cat != ErrCatControllerReject {
		t.Fatalf("category %s", cat)
	}
}

// officialReplay is an official replay-only campaign on a stand started with FR07 digests.
func officialReplay(t *testing.T, n int) *setup {
	s := replayOnly(t, n)
	dir := filepath.Dir(s.cfg.SeedFile)
	s.cfg.Mode = ModeOfficial
	s.cfg.Scenarios = []string{writeScenario(t, dir, "s1", "evaluation", s.env.seedLog, "a-drop")}
	s.env.declared = map[string]string{}
	for svc, img := range s.env.images {
		s.env.declared[svc] = strings.TrimPrefix(img, "sha256:")
	}
	return s
}

func TestOfficialReplayRequiresMatchingStandImageDigests(t *testing.T) {
	for name, mutate := range map[string]func(e *fakeEnv){
		"not set": func(e *fakeEnv) { e.declared = nil },
		"stale":   func(e *fakeEnv) { e.declared["payments"] = "0000" },
		"partial": func(e *fakeEnv) { delete(e.declared, "orders") },
	} {
		s := officialReplay(t, 2)
		mutate(s.env)
		if _, err := s.session(context.Background(), 0, false); err == nil || !strings.Contains(err.Error(), "STAND_IMAGE_DIGESTS") {
			t.Errorf("%s: %v", name, err)
		}
		if s.fc.runCalls != 0 {
			t.Errorf("%s: %d runs started", name, s.fc.runCalls)
		}
	}
	s := officialReplay(t, 2)
	if _, err := s.session(context.Background(), 0, false); err != nil {
		t.Fatal(err)
	}
	if got := s.summary(); got.StandImageDigests["payments"] == "" || got.IntegrityProblems != 0 {
		t.Fatalf("summary %+v", got)
	}
}

// A change during the last replay has no following preflight; the closing check finds it,
// and the campaign cannot be reported as meeting the target.
func TestReplayOnly_ChangeDuringLastReplayFailsIntegrity(t *testing.T) {
	s := replayOnly(t, 2)
	h := s.harness(0, false)
	defer h.Close()
	if err := h.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.out = writerFunc(func(p []byte) (int, error) {
		if strings.HasPrefix(string(p), "[2/2]") {
			s.env.mu.Lock()
			s.env.containerIDs["payments"] = "recreated"
			s.env.mu.Unlock()
		}
		return len(p), nil
	})
	if _, err := h.Run(context.Background()); err == nil {
		t.Fatal("change not detected")
	}
	r, err := Verify(s.dir())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) == 0 {
		t.Fatal("verify accepts the campaign")
	}
	if got := s.summary(); got.Target != TargetInvalid {
		t.Fatalf("target %s", got.Target)
	}
}

func TestReplayOnly_VerifyDetectsAReusedRunID(t *testing.T) {
	s := replayOnly(t, 2)
	if _, err := s.session(context.Background(), 0, false); err != nil {
		t.Fatal(err)
	}
	st, err := loadState(s.dir())
	if err != nil {
		t.Fatal(err)
	}
	a := st.trials["unit.dbg-a.original.t01"].records[1]
	b := st.trials["unit.dbg-a.original.t02"].records[1]
	b.Replay.RunIDs = a.Replay.RunIDs
	path := filepath.Join(s.dir(), trialsFile)
	mustRemove(t, path)
	for _, rec := range []*TrialRecord{a, b} {
		if err := appendJSONL(path, rec); err != nil {
			t.Fatal(err)
		}
	}
	r, err := Verify(s.dir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(r.Problems, "\n"), "used by more than one") {
		t.Fatalf("problems %v", r.Problems)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func mustRemove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}
