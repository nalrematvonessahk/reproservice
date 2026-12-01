package main

import (
	"strings"
	"testing"
)

func fpSetup(t *testing.T) (*setup, EnvFingerprint) {
	s := newSetup(t)
	fp, err := Fingerprint(s.env, s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s, fp
}

func TestFingerprint_OK(t *testing.T) {
	_, fp := fpSetup(t)
	if len(fp.Images) != len(requiredServices) || fp.StandDigest == "" || fp.SeedSHA256 == "" {
		t.Fatalf("incomplete fingerprint: %+v", fp)
	}
}

func TestFingerprint_SeedMismatchDetected(t *testing.T) {
	for name, mutate := range map[string]func(e *fakeEnv){
		"container seed file differs":               func(e *fakeEnv) { e.seedContainer = strings.Repeat("0", 64) },
		"controller loaded another seed at startup": func(e *fakeEnv) { e.seedLog = strings.Repeat("1", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSetup(t)
			mutate(s.env)
			_, err := Fingerprint(s.env, s.cfg)
			if err == nil || !strings.Contains(err.Error(), "seed hash mismatch") {
				t.Fatalf("expected a seed mismatch, got %v", err)
			}
		})
	}
}

func TestFingerprint_StandNotReady(t *testing.T) {
	s := newSetup(t)
	s.env.stopped = "proxy"
	if _, err := Fingerprint(s.env, s.cfg); err == nil || !strings.Contains(err.Error(), "proxy") {
		t.Fatalf("a stopped service must fail the fingerprint, got %v", err)
	}
	s2 := newSetup(t)
	delete(s2.env.images, "orders")
	if _, err := Fingerprint(s2.env, s2.cfg); err == nil || !strings.Contains(err.Error(), "orders: no container") {
		t.Fatalf("a missing service must fail the fingerprint, got %v", err)
	}
}

func TestCompareFingerprint_DetectsEveryKindOfDrift(t *testing.T) {
	_, pinned := fpSetup(t)
	cases := map[string]func(fp *EnvFingerprint){
		"image": func(fp *EnvFingerprint) {
			fp.Images = map[string]string{}
			for k, v := range pinned.Images {
				fp.Images[k] = v
			}
			fp.Images["payments"] = "sha256:rebuilt"
			fp.StandDigest = standDigest(fp.Images)
		},
		"commit": func(fp *EnvFingerprint) { fp.Commit = "deadbeef" },
		"seed":   func(fp *EnvFingerprint) { fp.SeedSHA256 = strings.Repeat("9", 64) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			now := pinned
			mutate(&now)
			err := compareFingerprint(pinned, now)
			if err == nil {
				t.Fatal("drift not detected")
			}
			if name == "image" && !strings.Contains(err.Error(), "image of payments") {
				t.Fatalf("error should name the service: %v", err)
			}
		})
	}
	if err := compareFingerprint(pinned, pinned); err != nil {
		t.Fatalf("identical fingerprints must compare equal: %v", err)
	}
}

func TestCheckModeEnvironment_DirtyTree(t *testing.T) {
	fp := EnvFingerprint{Dirty: true}
	if err := checkModeEnvironment(ModeDebug, fp); err != nil {
		t.Fatalf("debug may run on a dirty tree (recorded): %v", err)
	}
	for _, m := range []string{ModePilot, ModeOfficial} {
		if err := checkModeEnvironment(m, fp); err == nil {
			t.Fatalf("%s must require a clean tree", m)
		}
	}
}

func TestStandDigest_OrderIndependentAndSensitive(t *testing.T) {
	a := standDigest(map[string]string{"x": "1", "y": "2"})
	b := standDigest(map[string]string{"y": "2", "x": "1"})
	c := standDigest(map[string]string{"x": "1", "y": "3"})
	if a != b || a == c {
		t.Fatal("digest must depend on content only")
	}
}
