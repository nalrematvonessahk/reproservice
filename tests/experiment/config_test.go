package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func validConfig() *Config {
	c := &Config{Mode: ModeDebug, Campaign: "c1", BaseURL: "http://127.0.0.1:7100", Scenarios: []string{"a.json"},
		Algorithms: []string{"ddmin", "dependency_aware"}, Trials: 10, Replay: ReplayPolicy{Policy: ReplayPerTrial, Count: 30},
		ParentNotReproduced: ParentReduce}
	c.applyDefaults()
	return c
}

func TestValidate_AcceptsValidConfig(t *testing.T) {
	if err := validConfig().Validate(); err != nil {
		t.Fatal(err)
	}
}

// Experimental parameters have no defaults: a config that does not state them is rejected.
func TestValidate_ExperimentalFieldsHaveNoDefaults(t *testing.T) {
	c := &Config{Campaign: "c1", BaseURL: "http://127.0.0.1:7100"}
	c.applyDefaults()
	err := c.Validate()
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"mode is required", "scenarios", "algorithms", "trials", "replay.policy is required", "parent_not_reproduced is required"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %q:\n%v", want, err)
		}
	}
}

func TestValidate_RejectsBadValues(t *testing.T) {
	cases := map[string]func(c *Config){
		"unknown mode":           func(c *Config) { c.Mode = "final" },
		"campaign with slash":    func(c *Config) { c.Campaign = "../x" },
		"remote base url":        func(c *Config) { c.BaseURL = "http://10.0.0.5:7000" },
		"https base url":         func(c *Config) { c.BaseURL = "https://127.0.0.1:7100" },
		"base url with path":     func(c *Config) { c.BaseURL = "http://127.0.0.1:7100/api" },
		"unknown algorithm":      func(c *Config) { c.Algorithms = []string{"ddmin", "magic"} },
		"duplicate algorithm":    func(c *Config) { c.Algorithms = []string{"ddmin", "ddmin"} },
		"duplicate scenario":     func(c *Config) { c.Scenarios = []string{"a.json", "./a.json"} },
		"zero trials":            func(c *Config) { c.Trials = 0 },
		"too many trials":        func(c *Config) { c.Trials = 101 },
		"unknown replay policy":  func(c *Config) { c.Replay.Policy = "sometimes" },
		"per_trial without n":    func(c *Config) { c.Replay.Count = 0 },
		"none with count":        func(c *Config) { c.Replay = ReplayPolicy{Policy: ReplayNone, Count: 3} },
		"reduce timeout too low": func(c *Config) { c.ReduceTimeoutSeconds = 600 },
		"run timeout too low":    func(c *Config) { c.RunTimeoutSeconds = 5 },
		"unknown parent policy":  func(c *Config) { c.ParentNotReproduced = "skip" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c := validConfig()
			mutate(c)
			if err := c.Validate(); err == nil {
				t.Fatal("expected a validation error")
			}
		})
	}
}

func TestValidate_LoopbackHostsAccepted(t *testing.T) {
	for _, u := range []string{"http://127.0.0.1:7100", "http://localhost:7100", "http://[::1]:7100/"} {
		c := validConfig()
		c.BaseURL = u
		if err := c.Validate(); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
}

func TestLoadConfig_DefaultsAndUnknownFields(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "c.json")
	os.WriteFile(p, []byte(`{"mode":"debug","campaign":"c","base_url":"http://127.0.0.1:7100","scenarios":["a.json"],
		"algorithms":["ddmin"],"trials":1,"replay":{"policy":"none","count":0},"parent_not_reproduced":"reduce"}`), 0o644)
	c, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.ReduceTimeoutSeconds != defaultReduceTimeoutSeconds || c.ComposeProject != "reproservice" || c.SeedFile != defaultSeedFile {
		t.Fatalf("operational defaults not applied: %+v", c)
	}
	os.WriteFile(p, []byte(`{"mode":"debug","trails":3}`), 0o644)
	if _, err := LoadConfig(p); err == nil || !strings.Contains(err.Error(), "trails") {
		t.Fatalf("a misspelled field must be rejected, got %v", err)
	}
}

func TestScenarioAdmission(t *testing.T) {
	dir := t.TempDir()
	seed := strings.Repeat("ab", 32)
	other := strings.Repeat("cd", 32)
	load := func(id, kind, hash string) Scenario {
		scs, err := loadScenarios([]string{writeScenario(t, dir, id, kind, hash, "x")})
		if err != nil {
			t.Fatal(err)
		}
		return scs[0]
	}
	cases := []struct {
		name, mode, kind, hash, want string
		wantErr                      bool
	}{
		{"debug, verified", ModeDebug, DebugScenarioKind, seed, SeedVerified, false},
		{"debug, placeholder recorded", ModeDebug, DebugScenarioKind, "TO_BE_COMPUTED", SeedPlaceholder, false},
		{"debug, empty hash recorded as placeholder", ModeDebug, DebugScenarioKind, "", SeedPlaceholder, false},
		{"debug rejects evaluation scenario", ModeDebug, "", seed, "", true},
		{"debug rejects wrong seed", ModeDebug, DebugScenarioKind, other, "", true},
		{"debug rejects garbage hash", ModeDebug, DebugScenarioKind, "abc", "", true},
		{"pilot, verified", ModePilot, "", seed, SeedVerified, false},
		{"pilot rejects placeholder", ModePilot, "", "TO_BE_COMPUTED", "", true},
		{"pilot rejects debug scenario", ModePilot, DebugScenarioKind, seed, "", true},
		{"official rejects wrong seed", ModeOfficial, "", other, "", true},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc := load(strings.ReplaceAll("s"+string(rune('a'+i)), " ", ""), tc.kind, tc.hash)
			got, err := checkScenarioAdmission(tc.mode, sc, seed)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("got (%q, %v), want (%q, err=%v)", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

func TestLoadScenarios_RejectsInvalidAndDuplicateIDs(t *testing.T) {
	dir := t.TempDir()
	a := writeScenario(t, dir, "same", DebugScenarioKind, "", "x")
	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o755)
	b := writeScenario(t, sub, "same", DebugScenarioKind, "", "y")
	if _, err := loadScenarios([]string{a, b}); err == nil {
		t.Fatal("two files with the same scenario id must be rejected")
	}
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte(`{"schema_version":1,"id":"x"}`), 0o644)
	if _, err := loadScenarios([]string{bad}); err == nil {
		t.Fatal("a schema-invalid scenario must be rejected")
	}
}

func TestIdentityHash_ChangesWithWhatIsMeasured(t *testing.T) {
	dir := t.TempDir()
	p := writeScenario(t, dir, "s", DebugScenarioKind, "", "x")
	c := validConfig()
	scs, _ := loadScenarios([]string{p})
	base := identityOf(c, scs).Hash()

	c2 := validConfig()
	c2.BaseURL, c2.ReduceTimeoutSeconds = "http://127.0.0.1:7200", 1000 // operational: same identity
	if identityOf(c2, scs).Hash() != base {
		t.Fatal("base URL / timeouts must not change the campaign identity")
	}
	c3 := validConfig()
	c3.Trials = 9
	if identityOf(c3, scs).Hash() == base {
		t.Fatal("trial count must change the identity")
	}
	c4 := validConfig()
	c4.ParentNotReproduced = ParentRecordOnly
	if identityOf(c4, scs).Hash() == base {
		t.Fatal("the parent policy must change the identity")
	}
	writeScenario(t, dir, "s", DebugScenarioKind, "", "x", "y") // same path, new content
	scs2, _ := loadScenarios([]string{p})
	if identityOf(c, scs2).Hash() == base {
		t.Fatal("scenario content must change the identity")
	}
}
