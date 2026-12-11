package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"reproservice/internal/schema"
)

// Modes keep debug, pilot and official outputs strictly apart (separate directory trees
// and different admission rules for scenarios, seed hashes and the Git tree).
const (
	ModeDebug    = "debug"
	ModePilot    = "pilot"
	ModeOfficial = "official"
)

// DebugScenarioKind marks a scenario file as a harness debug scenario. Debug campaigns
// accept only such files; pilot/official campaigns reject them, so a debug scenario can
// never leak into experiment results (ADR-005: debug/tuning runs are not evaluation data).
const DebugScenarioKind = "experiment-debug"

// Replay policies. Which one the official experiment uses is a pending team decision
// (tests/EVALUATION.md "30 replays of the best scenario"), so there is no default.
const (
	ReplayNone           = "none"
	ReplayPerTrial       = "per_trial"
	ReplayPerAcceptedSet = "per_accepted_set"
	// ReplayOriginalSet is the replay-only campaign (nfr03.go): count runs of the full
	// intervention set, no reduction.
	ReplayOriginalSet = "original_set"
)

func (c *Config) replayOnly() bool { return c.Replay.Policy == ReplayOriginalSet }

// What to do when the parent run (full intervention set) does not end in
// ORIGINAL_FAILURE. Pending team decision, so there is no default.
const (
	ParentReduce     = "reduce"      // reduce anyway; the reducer re-verifies the full set itself
	ParentRecordOnly = "record_only" // record the parent outcome, start no reduction
)

var knownAlgorithms = map[string]bool{"ddmin": true, "sequential": true, "dependency_aware": true}

var (
	campaignRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	safeIDRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	hexHashRe  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type ReplayPolicy struct {
	Policy string `json:"policy"`
	Count  int    `json:"count"`
}

// Config is one campaign. Experimental parameters (mode, scenarios, algorithms, trials,
// replay, parent_not_reproduced) have no defaults and must be stated explicitly; only operational parameters
// (paths, timeouts, compose project) are defaulted.
type Config struct {
	Mode                 string       `json:"mode"`
	Campaign             string       `json:"campaign"`
	BaseURL              string       `json:"base_url"`
	Scenarios            []string     `json:"scenarios"`
	Algorithms           []string     `json:"algorithms"`
	Trials               int          `json:"trials"`
	Replay               ReplayPolicy `json:"replay"`
	ParentNotReproduced  string       `json:"parent_not_reproduced"`
	OutDir               string       `json:"out_dir,omitempty"`
	ComposeProject       string       `json:"compose_project,omitempty"`
	SeedFile             string       `json:"seed_file,omitempty"`
	ReduceTimeoutSeconds int          `json:"reduce_timeout_seconds,omitempty"`
	RunTimeoutSeconds    int          `json:"run_timeout_seconds,omitempty"`
}

const (
	defaultOutDir         = "tests/experiment/out"
	defaultComposeProject = "reproservice"
	defaultSeedFile       = "deploy/sql/seed.sql"
	// The reducer's wall-clock budget is clamped to 600 s (NFR06); /reduce is synchronous
	// and the controller cancels the reduction if the client goes away, so the client
	// timeout must comfortably exceed the budget.
	defaultReduceTimeoutSeconds = 900
	minReduceTimeoutSeconds     = 660
	defaultRunTimeoutSeconds    = 60
)

func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	c.applyDefaults()
	return &c, nil
}

func (c *Config) applyDefaults() {
	if c.OutDir == "" {
		c.OutDir = defaultOutDir
	}
	if c.ComposeProject == "" {
		c.ComposeProject = defaultComposeProject
	}
	if c.SeedFile == "" {
		c.SeedFile = defaultSeedFile
	}
	if c.ReduceTimeoutSeconds == 0 {
		c.ReduceTimeoutSeconds = defaultReduceTimeoutSeconds
	}
	if c.RunTimeoutSeconds == 0 {
		c.RunTimeoutSeconds = defaultRunTimeoutSeconds
	}
}

// Validate checks the config itself (not the scenario files or the stand).
func (c *Config) Validate() error {
	var errs []string
	add := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }

	switch c.Mode {
	case ModeDebug, ModePilot, ModeOfficial:
	case "":
		add("mode is required (debug, pilot or official)")
	default:
		add("unknown mode %q (debug, pilot or official)", c.Mode)
	}
	if !campaignRe.MatchString(c.Campaign) {
		add("campaign %q must match %s", c.Campaign, campaignRe)
	}
	if err := validateBaseURL(c.BaseURL); err != nil {
		add("base_url: %v", err)
	}
	if len(c.Scenarios) == 0 {
		add("scenarios: at least one scenario file is required")
	}
	seen := map[string]bool{}
	for _, s := range c.Scenarios {
		p := filepath.Clean(s)
		if seen[p] {
			add("scenarios: duplicate file %q", s)
		}
		seen[p] = true
	}
	if len(c.Algorithms) == 0 && !c.replayOnly() {
		add("algorithms: at least one algorithm is required (no default)")
	}
	seenAlgo := map[string]bool{}
	for _, a := range c.Algorithms {
		if !knownAlgorithms[a] {
			add("algorithms: unknown algorithm %q", a)
		}
		if seenAlgo[a] {
			add("algorithms: duplicate %q", a)
		}
		seenAlgo[a] = true
	}
	if c.replayOnly() {
		if len(c.Scenarios) != 1 || len(c.Algorithms) != 0 || c.Trials != 0 || c.ParentNotReproduced != "" {
			add("replay policy %s takes exactly one scenario and no algorithms, trials or parent_not_reproduced", ReplayOriginalSet)
		}
	} else if c.Trials < 1 || c.Trials > 100 {
		add("trials must be in [1,100] (no default), got %d", c.Trials)
	}
	switch c.Replay.Policy {
	case ReplayNone:
		if c.Replay.Count != 0 {
			add("replay: count must be 0 for policy none")
		}
	case ReplayPerTrial, ReplayPerAcceptedSet, ReplayOriginalSet:
		if c.Replay.Count < 1 || c.Replay.Count > 1000 {
			add("replay: count must be in [1,1000], got %d", c.Replay.Count)
		}
	case "":
		add("replay.policy is required (none, per_trial, per_accepted_set or original_set; no default)")
	default:
		add("replay: unknown policy %q", c.Replay.Policy)
	}
	switch c.ParentNotReproduced {
	case ParentReduce, ParentRecordOnly:
	case "":
		if c.replayOnly() {
			break
		}
		add("parent_not_reproduced is required (reduce or record_only; no default)")
	default:
		add("parent_not_reproduced: unknown value %q (reduce or record_only)", c.ParentNotReproduced)
	}
	if c.ReduceTimeoutSeconds < minReduceTimeoutSeconds {
		add("reduce_timeout_seconds must be >= %d (reduction budget is up to 600 s), got %d", minReduceTimeoutSeconds, c.ReduceTimeoutSeconds)
	}
	if c.RunTimeoutSeconds < 20 {
		add("run_timeout_seconds must be >= 20 (checkout timeout is 15 s), got %d", c.RunTimeoutSeconds)
	}
	if !safeIDRe.MatchString(c.ComposeProject) {
		add("compose_project %q is not a valid name", c.ComposeProject)
	}
	if len(errs) > 0 {
		return fmt.Errorf("invalid config:\n  - %s", strings.Join(errs, "\n  - "))
	}
	return nil
}

// validateBaseURL accepts only an http URL on a loopback host: the controller API is
// localhost-only (NFR01) and the harness must never drive a remote stand by mistake.
func validateBaseURL(raw string) error {
	if raw == "" {
		return fmt.Errorf("required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "http" || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return fmt.Errorf("%q must look like http://127.0.0.1:<port>", raw)
	}
	host := u.Hostname()
	if host != "localhost" {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return fmt.Errorf("host %q is not loopback", host)
		}
	}
	return nil
}

// Scenario is a loaded, schema-validated scenario file plus its content hash.
type Scenario struct {
	Path   string
	Bytes  []byte
	SHA256 string
	Parsed *schema.Scenario
}

func loadScenarios(paths []string) ([]Scenario, error) {
	var out []Scenario
	ids := map[string]string{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read scenario: %w", err)
		}
		sc, err := schema.ParseScenario(b)
		if err != nil {
			return nil, fmt.Errorf("scenario %s: %w", p, err)
		}
		if !safeIDRe.MatchString(sc.ID) {
			return nil, fmt.Errorf("scenario %s: id %q is not usable in trial IDs", p, sc.ID)
		}
		if other, dup := ids[sc.ID]; dup {
			return nil, fmt.Errorf("scenario id %q appears in both %s and %s", sc.ID, other, p)
		}
		ids[sc.ID] = p
		out = append(out, Scenario{Path: filepath.ToSlash(filepath.Clean(p)), Bytes: b, SHA256: sha256Hex(b), Parsed: sc})
	}
	return out, nil
}

// Seed-hash status of a scenario relative to the seed file actually loaded by the stand.
const (
	SeedVerified    = "verified"
	SeedPlaceholder = "placeholder"
)

const seedPlaceholder = "TO_BE_COMPUTED"

// checkScenarioAdmission enforces the mode rules for one scenario and returns its
// seed-hash status. Debug campaigns run only debug scenarios and may carry the seed-hash
// placeholder (recorded, never hidden); pilot/official campaigns refuse debug scenarios
// and require the scenario's seed_hash to equal the stand's seed.
func checkScenarioAdmission(mode string, sc Scenario, seedSHA256 string) (string, error) {
	isDebug := sc.Parsed.Kind == DebugScenarioKind
	if mode == ModeDebug && !isDebug {
		return "", fmt.Errorf("scenario %s: debug campaigns accept only kind %q scenarios", sc.Path, DebugScenarioKind)
	}
	if mode != ModeDebug && isDebug {
		return "", fmt.Errorf("scenario %s: kind %q scenarios are not allowed in %s campaigns", sc.Path, DebugScenarioKind, mode)
	}
	h := sc.Parsed.Environment.SeedHash
	switch {
	case h == seedSHA256:
		return SeedVerified, nil
	case h == "" || h == seedPlaceholder:
		if mode == ModeDebug {
			return SeedPlaceholder, nil
		}
		return "", fmt.Errorf("scenario %s: seed_hash is a placeholder; %s campaigns require the real seed hash %s", sc.Path, mode, seedSHA256)
	case hexHashRe.MatchString(h):
		return "", fmt.Errorf("scenario %s: seed_hash %s does not match the stand seed %s", sc.Path, h, seedSHA256)
	default:
		return "", fmt.Errorf("scenario %s: seed_hash %q is neither a sha256 nor the placeholder", sc.Path, h)
	}
}

// CampaignIdentity is everything that defines WHAT a campaign measures. A resumed
// campaign must have an identical identity; operational settings (base URL, timeouts)
// may change between sessions and are recorded per session instead.
type CampaignIdentity struct {
	Mode       string             `json:"mode"`
	Campaign   string             `json:"campaign"`
	Scenarios  []ScenarioIdentity `json:"scenarios"`
	Algorithms []string           `json:"algorithms"`
	Trials     int                `json:"trials"`
	Replay     ReplayPolicy       `json:"replay"`
	Parent     string             `json:"parent_not_reproduced"`
	SeedFile   string             `json:"seed_file"`
}

type ScenarioIdentity struct {
	Path   string `json:"path"`
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
}

func identityOf(c *Config, scs []Scenario) CampaignIdentity {
	id := CampaignIdentity{
		Mode: c.Mode, Campaign: c.Campaign, Algorithms: append([]string{}, c.Algorithms...),
		Trials: c.Trials, Replay: c.Replay, Parent: c.ParentNotReproduced, SeedFile: filepath.ToSlash(filepath.Clean(c.SeedFile)),
	}
	for _, s := range scs {
		id.Scenarios = append(id.Scenarios, ScenarioIdentity{Path: s.Path, ID: s.Parsed.ID, SHA256: s.SHA256})
	}
	return id
}

func (id CampaignIdentity) Hash() string {
	b, _ := json.Marshal(id)
	return sha256Hex(b)
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
