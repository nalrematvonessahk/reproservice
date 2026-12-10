package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Env is everything the harness learns from outside the controller API: Git, the
// running Docker Compose stand, the metadata database (read-only) and the host. It is an
// interface so preflight and trial logic are unit-tested without Docker.
type Env interface {
	GitState(outDir string) (commit string, dirty bool, err error)
	StandContainers(project string) (map[string]Container, error)
	ContainerFileSHA256(container, path string) (string, error)
	ContainerLogSeedHash(container string) (string, error)
	ContainerEnv(container, key string) (string, error)
	MetaQueryJSON(container, sql string) ([]byte, error)
	HostSnapshot() map[string]string
	DockerInfo() map[string]string
}

type Container struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ImageID  string `json:"image_id"`
	State    string `json:"state"`
	Revision string `json:"revision"` // org.opencontainers.image.revision label, "" if absent
}

// requiredServices are the compose services of deploy/docker-compose.yml; builtServices
// are the ones built from this repository (deploy/Dockerfile.go-service), which carry
// the source revision label.
var (
	requiredServices = []string{"controller", "inventory", "orders", "payments", "postgres-meta", "postgres-testapp", "proxy"}
	builtServices    = []string{"controller", "inventory", "orders", "payments", "proxy"}
)

const (
	containerSeedPath = "/deploy/sql/seed.sql" // see deploy/Dockerfile.go-service
	revisionLabel     = "org.opencontainers.image.revision"
	dirtySuffix       = "-dirty"
)

// shellEnv is the real Env. It only runs read-only commands: git status, docker inspect,
// docker exec sha256sum / psql SELECT, docker logs, and host status tools.
type shellEnv struct{ timeout time.Duration }

func (e shellEnv) run(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), e.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, truncate(strings.TrimSpace(stderr.String()), 300))
	}
	return out, nil
}

// GitState returns HEAD and whether the working tree differs from it (tracked changes or
// untracked files), ignoring the harness output directory when it lies inside the
// repository. The harness must run from the repository root: scenario, seed and output
// paths are relative to it, and the dirty check must cover the whole tree.
func (e shellEnv) GitState(outDir string) (string, bool, error) {
	top, err := e.run("git", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false, err
	}
	root, err := filepath.EvalSymlinks(strings.TrimSpace(string(top)))
	if err != nil {
		return "", false, err
	}
	cwd, _ := os.Getwd()
	if c, err := filepath.EvalSymlinks(cwd); err != nil || c != root {
		return "", false, fmt.Errorf("run the harness from the repository root %s (current directory %s)", root, cwd)
	}
	out, err := e.run("git", "rev-parse", "HEAD")
	if err != nil {
		return "", false, err
	}
	args := []string{"status", "--porcelain", "--untracked-files=all", "--", "."}
	if rel, ok := relInside(root, outDir); ok {
		// Pilot/official outputs live in the repo and must not make the tree "dirty" for
		// the campaign's own later trials.
		args = append(args, ":(exclude)"+rel)
	}
	st, err := e.run("git", args...)
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(string(out)), len(bytes.TrimSpace(st)) > 0, nil
}

// relInside returns p relative to root when p is inside root.
func relInside(root, p string) (string, bool) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", false
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		abs = r
	} else if r, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		abs = filepath.Join(r, filepath.Base(abs)) // the output dir may not exist yet
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func (e shellEnv) StandContainers(project string) (map[string]Container, error) {
	ids, err := e.run("docker", "ps", "-aq", "--filter", "label=com.docker.compose.project="+project)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(string(ids))
	out := map[string]Container{}
	if len(fields) == 0 {
		return out, nil
	}
	format := `{{index .Config.Labels "com.docker.compose.service"}}|{{.Name}}|{{.Image}}|{{.State.Status}}|{{.Id}}|{{index .Config.Labels "` + revisionLabel + `"}}`
	b, err := e.run("docker", append([]string{"inspect", "-f", format}, fields...)...)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		p := strings.Split(line, "|")
		if len(p) != 6 {
			continue
		}
		if prev, dup := out[p[0]]; dup && prev.State == "running" {
			continue // keep the running container if an old exited one shares the service
		}
		rev := p[5]
		if rev == "<no value>" {
			rev = ""
		}
		out[p[0]] = Container{ID: p[4], Name: strings.TrimPrefix(p[1], "/"), ImageID: p[2], State: p[3], Revision: rev}
	}
	return out, nil
}

func (e shellEnv) ContainerFileSHA256(container, path string) (string, error) {
	b, err := e.run("docker", "exec", container, "sha256sum", path)
	if err != nil {
		return "", err
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return "", fmt.Errorf("sha256sum %s: empty output", path)
	}
	return f[0], nil
}

var seedLogRe = regexp.MustCompile(`seed hash ([0-9a-f]{64})`)

// ContainerLogSeedHash reads the seed hash the controller logged at startup
// (internal/controller/main.go) -- the hash of the seed file the runner actually loaded.
func (e shellEnv) ContainerLogSeedHash(container string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), e.timeout)
	defer cancel()
	b, err := exec.CommandContext(ctx, "docker", "logs", container).CombinedOutput() // the controller logs to stderr
	if err != nil {
		return "", fmt.Errorf("docker logs %s: %v", container, err)
	}
	m := seedLogRe.FindAllSubmatch(b, -1)
	if len(m) == 0 {
		return "", fmt.Errorf("no 'seed hash' line in %s logs", container)
	}
	return string(m[len(m)-1][1]), nil
}

// ContainerEnv returns one variable of the container's configured environment, "" if unset.
func (e shellEnv) ContainerEnv(container, key string) (string, error) {
	b, err := e.run("docker", "inspect", "-f", `{{range .Config.Env}}{{println .}}{{end}}`, container)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, key+"="); ok {
			return v, nil
		}
	}
	return "", nil
}

// MetaQueryJSON runs one SELECT in the metadata DB and returns its single JSON value.
// Callers embed only identifiers validated by safeIDRe.
func (e shellEnv) MetaQueryJSON(container, sql string) ([]byte, error) {
	// The session is forced read-only, so the harness cannot change platform metadata.
	b, err := e.run("docker", "exec", "-e", "PGOPTIONS=-c default_transaction_read_only=on", container,
		"psql", "-U", "reproservice", "-d", "reproservice_meta", "-v", "ON_ERROR_STOP=1", "-X", "-q", "-A", "-t", "-c", sql)
	if err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b), nil
}

func (e shellEnv) HostSnapshot() map[string]string {
	m := map[string]string{"captured_at": time.Now().UTC().Format(time.RFC3339)}
	try := func(key string, name string, args ...string) {
		if b, err := e.run(name, args...); err == nil {
			m[key] = strings.TrimSpace(string(b))
		} else {
			m[key] = "unavailable: " + err.Error()
		}
	}
	switch runtime.GOOS {
	case "darwin":
		try("loadavg", "sysctl", "-n", "vm.loadavg")
		try("power", "pmset", "-g", "batt")
		try("top_cpu_processes", "sh", "-c", "ps -Ao pcpu,pmem,comm -r | head -9 | sed 's#.*/##'")
	case "linux":
		try("loadavg", "cat", "/proc/loadavg")
		try("top_cpu_processes", "sh", "-c", "ps -eo pcpu,pmem,comm --sort=-pcpu | head -9")
	default:
		m["note"] = "host snapshot not implemented for " + runtime.GOOS
	}
	return m
}

func (e shellEnv) DockerInfo() map[string]string {
	m := map[string]string{}
	if b, err := e.run("docker", "info", "--format", "{{.ServerVersion}}|{{.NCPU}}|{{.MemTotal}}|{{.OperatingSystem}}|{{.Architecture}}|{{.CgroupVersion}}"); err == nil {
		p := strings.Split(strings.TrimSpace(string(b)), "|")
		keys := []string{"server_version", "ncpu", "mem_total_bytes", "operating_system", "architecture", "cgroup_version"}
		for i := range p {
			if i < len(keys) {
				m[keys[i]] = p[i]
			}
		}
	} else {
		m["error"] = err.Error()
	}
	if b, err := e.run("docker", "compose", "version", "--short"); err == nil {
		m["compose_version"] = strings.TrimSpace(string(b))
	}
	return m
}

// EnvFingerprint is the environment that every trial of a campaign must share
// (tests/EVALUATION.md "Одинаковые image digests, seed ...").
type EnvFingerprint struct {
	Commit       string            `json:"commit"`
	Dirty        bool              `json:"dirty"`
	Images       map[string]string `json:"images"` // compose service -> image ID (content digest)
	StandDigest  string            `json:"stand_digest"`
	SeedSHA256   string            `json:"seed_sha256"`
	Containers   map[string]string `json:"containers"`    // compose service -> container name
	ContainerIDs map[string]string `json:"container_ids"` // compose service -> container ID (recreation = drift)
	Revisions    map[string]string `json:"revisions"`     // built service -> source revision label
	// Provenance says whether the built images demonstrably come from the recorded commit:
	// "match" (every built image is labelled with exactly Commit), or a description of
	// why not. Pilot/official campaigns require "match" and a clean tree.
	Provenance string `json:"provenance"`
	// StandImageDigests is what the controller was told the stand runs (FR07). Recorded
	// by replay-only campaigns.
	StandImageDigests map[string]string `json:"stand_image_digests,omitempty"`
}

const provenanceMatch = "match"

// standDigest is one hash over the sorted service=imageID pairs.
func standDigest(images map[string]string) string {
	keys := make([]string, 0, len(images))
	for k := range images {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s\n", k, images[k])
	}
	return sha256Hex([]byte(b.String()))
}

// provenanceOf compares the revision labels of the built images with the commit.
func provenanceOf(commit string, revisions map[string]string) string {
	var bad []string
	for _, svc := range builtServices {
		switch r := revisions[svc]; {
		case r == commit:
		case r == "" || r == "unknown":
			bad = append(bad, svc+": no source revision label (built without SOURCE_REVISION)")
		case r == commit+dirtySuffix:
			bad = append(bad, svc+": built from a dirty tree at this commit")
		default:
			bad = append(bad, fmt.Sprintf("%s: built from %s, not %s", svc, r, commit))
		}
	}
	if len(bad) == 0 {
		return provenanceMatch
	}
	return strings.Join(bad, "; ")
}

// Fingerprint inspects Git, the stand and the seed, and fails on anything that would make
// a trial's starting conditions unknown: a missing/stopped service, or a seed file whose
// hash differs between the repository, the controller container and the controller's own
// startup log (the runner refuses a seed that changed after startup; this also catches a
// container built from a different seed than the repository has now).
func Fingerprint(env Env, c *Config) (EnvFingerprint, error) {
	var fp EnvFingerprint
	commit, dirty, err := env.GitState(c.OutDir)
	if err != nil {
		return fp, fmt.Errorf("git: %w", err)
	}
	fp.Commit, fp.Dirty = commit, dirty

	cs, err := env.StandContainers(c.ComposeProject)
	if err != nil {
		return fp, fmt.Errorf("stand: %w", err)
	}
	fp.Images, fp.Containers, fp.ContainerIDs, fp.Revisions = map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
	var problems []string
	for _, svc := range requiredServices {
		ct, ok := cs[svc]
		switch {
		case !ok:
			problems = append(problems, svc+": no container")
		case ct.State != "running":
			problems = append(problems, fmt.Sprintf("%s: container %s is %s", svc, ct.Name, ct.State))
		default:
			fp.Images[svc], fp.Containers[svc], fp.ContainerIDs[svc] = ct.ImageID, ct.Name, ct.ID
		}
	}
	if len(problems) > 0 {
		return fp, fmt.Errorf("stand (compose project %q) not ready: %s", c.ComposeProject, strings.Join(problems, "; "))
	}
	for _, svc := range builtServices {
		fp.Revisions[svc] = cs[svc].Revision
	}
	fp.Provenance = provenanceOf(fp.Commit, fp.Revisions)
	fp.StandDigest = standDigest(fp.Images)

	repoSeed, err := os.ReadFile(c.SeedFile)
	if err != nil {
		return fp, fmt.Errorf("seed: %w", err)
	}
	fp.SeedSHA256 = sha256Hex(repoSeed)
	inContainer, err := env.ContainerFileSHA256(fp.Containers["controller"], containerSeedPath)
	if err != nil {
		return fp, fmt.Errorf("seed: %w", err)
	}
	logged, err := env.ContainerLogSeedHash(fp.Containers["controller"])
	if err != nil {
		return fp, fmt.Errorf("seed: %w", err)
	}
	if inContainer != fp.SeedSHA256 || logged != fp.SeedSHA256 {
		return fp, fmt.Errorf("seed hash mismatch: repository %s, controller container file %s, controller startup log %s", fp.SeedSHA256, inContainer, logged)
	}
	if c.replayOnly() {
		if fp.StandImageDigests, err = standImageDigests(env, fp, c.Mode != ModeDebug); err != nil {
			return fp, err
		}
	}
	return fp, nil
}

// standImageDigests reads the controller's STAND_IMAGE_DIGESTS (written by
// scripts/stand-up.sh). Without it the controller skips the FR07 image check, and a stale
// value pins versions to images that are not running; when required, every stand service
// must be declared with the image it actually runs.
func standImageDigests(env Env, fp EnvFingerprint, required bool) (map[string]string, error) {
	raw, err := env.ContainerEnv(fp.Containers["controller"], "STAND_IMAGE_DIGESTS")
	if err != nil {
		return nil, fmt.Errorf("STAND_IMAGE_DIGESTS: %w", err)
	}
	var declared map[string]string
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &declared); err != nil {
			return nil, fmt.Errorf("STAND_IMAGE_DIGESTS: %w", err)
		}
	}
	if !required {
		return declared, nil
	}
	var bad []string
	for _, svc := range requiredServices {
		if strings.TrimPrefix(declared[svc], "sha256:") != strings.TrimPrefix(fp.Images[svc], "sha256:") {
			bad = append(bad, fmt.Sprintf("%s: declared %q, running %q", svc, declared[svc], fp.Images[svc]))
		}
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("STAND_IMAGE_DIGESTS does not describe the running stand (FR07): %s", strings.Join(bad, "; "))
	}
	return declared, nil
}

// compareFingerprint reports every difference between the pinned campaign environment
// and the current one. Any difference aborts the campaign: trials of one campaign must
// share the commit, images, containers and seed.
func compareFingerprint(pinned, now EnvFingerprint) error {
	var diffs []string
	if pinned.Commit != now.Commit {
		diffs = append(diffs, fmt.Sprintf("git commit %s -> %s", pinned.Commit, now.Commit))
	}
	if pinned.SeedSHA256 != now.SeedSHA256 {
		diffs = append(diffs, fmt.Sprintf("seed %s -> %s", pinned.SeedSHA256, now.SeedSHA256))
	}
	for _, svc := range requiredServices {
		if pinned.Images[svc] != now.Images[svc] {
			diffs = append(diffs, fmt.Sprintf("image of %s %s -> %s", svc, pinned.Images[svc], now.Images[svc]))
		} else if pinned.ContainerIDs[svc] != now.ContainerIDs[svc] {
			diffs = append(diffs, fmt.Sprintf("container of %s was recreated (%s -> %s)", svc, short(pinned.ContainerIDs[svc]), short(now.ContainerIDs[svc])))
		}
	}
	if len(diffs) == 0 && pinned.StandDigest != now.StandDigest {
		diffs = append(diffs, fmt.Sprintf("stand digest %s -> %s", pinned.StandDigest, now.StandDigest))
	}
	if len(diffs) > 0 {
		return fmt.Errorf("environment differs from the campaign manifest: %s", strings.Join(diffs, "; "))
	}
	return nil
}

// checkModeEnvironment applies the mode's rules to the current environment. Debug runs
// may use a dirty tree and unlabelled images (both are recorded); pilot and official runs
// need a clean tree and images provably built from the recorded commit.
func checkModeEnvironment(mode string, fp EnvFingerprint) error {
	if mode == ModeDebug {
		return nil
	}
	if fp.Dirty {
		return fmt.Errorf("%s campaigns require a clean Git working tree (outside the output directory); commit or stash first", mode)
	}
	if fp.Provenance != provenanceMatch {
		return fmt.Errorf("%s campaigns require images built from commit %s (rebuild with SOURCE_REVISION, see tests/experiment/README.md): %s", mode, fp.Commit, fp.Provenance)
	}
	return nil
}

// sourceRevision is the value to build the stand with: the commit, marked dirty when the
// tree has changes (the harness output directory excluded).
func sourceRevision(env Env, outDir string) (string, error) {
	commit, dirty, err := env.GitState(outDir)
	if err != nil {
		return "", err
	}
	if dirty {
		return commit + dirtySuffix, nil
	}
	return commit, nil
}
