package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"reproservice/internal/schema"
)

// Process-level tests (TC-FR14): build the real binary outside the repository and
// check the exit status the operating system reports, which is what a CI runner sees.

var (
	binOnce sync.Once
	binDir  string
	binPath string
	binErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if binDir != "" {
		os.RemoveAll(binDir)
	}
	os.Exit(code)
}

func reprocliBinary(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("process-level tests build the binary; skipped with -short")
	}
	binOnce.Do(func() {
		binDir, binErr = os.MkdirTemp("", "reprocli-test-")
		if binErr != nil {
			return
		}
		binPath = filepath.Join(binDir, "reprocli")
		if runtime.GOOS == "windows" {
			binPath += ".exe"
		}
		if out, err := exec.Command("go", "build", "-o", binPath, "reproservice/cmd/reprocli").CombinedOutput(); err != nil {
			binErr = fmt.Errorf("go build: %v\n%s", err, out)
		}
	})
	if binErr != nil {
		t.Fatal(binErr)
	}
	return binPath
}

type procResult struct {
	code   int
	out    output
	stdout string
	stderr string
}

func processCommand(ctx context.Context, name string, argv ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, argv...)
	cmd.Env = append(os.Environ(), envBaseURL+"=") // never inherit a developer's controller URL
	return cmd
}

func exitCode(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("process did not run: %v", err)
	}
	return ee.ExitCode()
}

func runBinary(t *testing.T, argv []string) procResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := processCommand(ctx, reprocliBinary(t), argv...)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	code := exitCode(t, cmd.Run())
	r := procResult{code: code, stdout: so.String(), stderr: se.String()}
	r.out = decodeSingleJSON(t, r.stdout)
	checkResultConsistency(t, code, r.out, r.stderr)
	return r
}

func TestProcess_EveryDocumentedExitCode(t *testing.T) {
	dead := func(t *testing.T) string {
		fc := newFake(t, nil)
		url := fc.URL()
		fc.srv.Close()
		return url
	}
	type tc struct {
		name string
		want int
		argv func(t *testing.T) []string
	}
	verdict := func(name string, final step, want int) tc {
		return tc{name, want, func(t *testing.T) []string { return args(t, newFake(t, progress(final)).URL()) }}
	}
	cases := []tc{
		verdict("PASS", completed(schema.OutcomePass), 0),
		verdict("ORIGINAL_FAILURE", completed(schema.OutcomeOriginalFailure), 10),
		verdict("OTHER_FAILURE", completed(schema.OutcomeOtherFailure), 11),
		verdict("TIMEOUT", completed(schema.OutcomeTimeout), 12),
		verdict("INAPPLICABLE", completed(schema.OutcomeInapplicable), 13),
		verdict("CANCELLED", step{state: schema.StateCancelled}, 14),
		verdict("INFRA_ERROR", step{state: schema.StateInfraError, stop: "reset failed"}, 20),
		{"CONTROLLER_ERROR", 21, func(t *testing.T) []string { return args(t, dead(t)) }},
		{"WAIT_TIMEOUT", 22, func(t *testing.T) []string {
			return args(t, newFake(t, stuckRunning).URL(), "-timeout", "200ms")
		}},
		{"USAGE_ERROR", 64, func(t *testing.T) []string { return []string{"run"} }},
		{"INVALID_SCENARIO", 65, func(t *testing.T) []string {
			return []string{"run", "-scenario", writeFile(t, "bad.json", `{"schema_version": 1}`)}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := runBinary(t, c.argv(t))
			if r.code != c.want {
				t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", r.code, c.want, r.stdout, r.stderr)
			}
		})
	}
	// 130 (INTERRUPTED) needs a real signal: see process_unix_test.go.
}

// Documents why CI must run the compiled binary: `go run` reports any non-zero exit
// status of the program as 1, which would erase the verdict.
func TestProcess_GoRunCollapsesExitCodes(t *testing.T) {
	reprocliBinary(t) // honours -short
	fc := newFake(t, progress(completed(schema.OutcomeOriginalFailure)))
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := processCommand(ctx, "go", append([]string{"run", "reproservice/cmd/reprocli"}, args(t, fc.URL())...)...)
	var so bytes.Buffer
	cmd.Stdout = &so
	code := exitCode(t, cmd.Run())
	out := decodeSingleJSON(t, so.String())
	if out.ExitCode != exitViolation || code != 1 {
		t.Fatalf("program decided %d, go run exited %d (expected the collapse to 1)", out.ExitCode, code)
	}
	if !strings.Contains(so.String(), `"result":"VIOLATION"`) {
		t.Fatalf("unexpected stdout %s", so.String())
	}
}
