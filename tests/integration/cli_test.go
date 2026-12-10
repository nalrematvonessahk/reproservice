//go:build integration

// TC-FR14 live coverage: the compiled reprocli binary against the real Docker Compose
// stand. Like the rest of this package it is skipped by a plain `go test ./...`.
//
//	REPRO_CONTROLLER_URL=http://127.0.0.1:7100 go test -tags=integration -run 'TestCLI_' -v ./tests/integration/
//
// REPRO_CONTROLLER_URL defaults to http://127.0.0.1:7000 (macOS: use the 7100 override,
// see deploy/compose.local-port.yml). TestCLI_InfraErrorExitCode stops a stand service
// and runs only with REPRO_CLI_DISRUPTIVE=1.
package integration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func cliBaseURL() string {
	if u := os.Getenv("REPRO_CONTROLLER_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return base
}

// cliBuild builds reprocli, or uses the binary REPRO_CLI_BINARY points to (a host
// without a Go toolchain runs a binary cross-compiled in a container).
func cliBuild(t *testing.T) string {
	t.Helper()
	if prebuilt := os.Getenv("REPRO_CLI_BINARY"); prebuilt != "" {
		return prebuilt
	}
	bin := filepath.Join(t.TempDir(), "reprocli")
	if runtime.GOOS == "windows" {
		bin += ".exe" // go build -o writes the name as given; exec needs the extension
	}
	if out, err := exec.Command("go", "build", "-o", bin, "reproservice/cmd/reprocli").CombinedOutput(); err != nil {
		t.Fatalf("go build reprocli: %v\n%s", err, out)
	}
	return bin
}

type cliOutput struct {
	Result           string `json:"result"`
	ExitCode         int    `json:"exit_code"`
	RunID            string `json:"run_id"`
	State            string `json:"state"`
	Outcome          string `json:"outcome"`
	StopReason       string `json:"stop_reason"`
	DeadlineExceeded bool   `json:"deadline_exceeded"`
	Cancel           *struct {
		Reason                string `json:"reason"`
		Status                string `json:"status"`
		Error                 string `json:"error"`
		TerminalStateObserved bool   `json:"terminal_state_observed"`
	} `json:"cancel"`
	Error *struct {
		Kind string `json:"kind"`
		Code string `json:"code"`
	} `json:"error"`
}

// cliProc is one running reprocli process. created receives the run ID as soon as the
// CLI reports it on stderr.
type cliProc struct {
	cmd     *exec.Cmd
	stdout  bytes.Buffer
	mu      sync.Mutex
	stderr  strings.Builder
	created chan string
	done    chan struct{}
}

var createdLine = regexp.MustCompile(`run (\S+) created`)

func cliStart(t *testing.T, bin, scenarioPath string, extra ...string) *cliProc {
	t.Helper()
	argv := append([]string{"run", "-scenario", scenarioPath, "-base-url", cliBaseURL(), "-poll-interval", "200ms"}, extra...)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	p := &cliProc{cmd: exec.CommandContext(ctx, bin, argv...), created: make(chan string, 1), done: make(chan struct{})}
	p.cmd.Env = append(os.Environ(), "REPRO_CONTROLLER_URL=")
	p.cmd.Stdout = &p.stdout
	pipe, err := p.cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(p.done)
		sc := bufio.NewScanner(pipe)
		for sc.Scan() {
			line := sc.Text()
			p.mu.Lock()
			p.stderr.WriteString(line + "\n")
			p.mu.Unlock()
			if m := createdLine.FindStringSubmatch(line); m != nil {
				select {
				case p.created <- m[1]:
				default:
				}
			}
		}
	}()
	return p
}

func (p *cliProc) stderrText() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stderr.String()
}

func (p *cliProc) waitCreated(t *testing.T) string {
	t.Helper()
	select {
	case id := <-p.created:
		return id
	case <-time.After(60 * time.Second):
		t.Fatalf("CLI never created a run; stderr:\n%s", p.stderrText())
		return ""
	}
}

func (p *cliProc) wait(t *testing.T) (int, cliOutput) {
	t.Helper()
	<-p.done // stderr fully read before Wait closes the pipe
	err := p.cmd.Wait()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("reprocli did not run: %v", err)
		}
		code = ee.ExitCode()
	}
	var out cliOutput
	if err := json.Unmarshal(p.stdout.Bytes(), &out); err != nil || strings.Count(p.stdout.String(), "\n") != 1 {
		t.Fatalf("stdout is not exactly one JSON result (%v): %q\nstderr:\n%s", err, p.stdout.String(), p.stderrText())
	}
	if out.ExitCode != code {
		t.Fatalf("JSON exit_code %d != process exit %d", out.ExitCode, code)
	}
	return code, out
}

func cliRun(t *testing.T, bin, scenarioPath string, extra ...string) (int, cliOutput, string) {
	t.Helper()
	p := cliStart(t, bin, scenarioPath, extra...)
	code, out := p.wait(t)
	return code, out, p.stderrText()
}

func cliScenario(t *testing.T, name string, body []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name+".json")
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestCLI_BuildProducesRunnableBinary checks that the binary cliBuild writes is the one
// exec.Command can start (DEMO-65: without .exe it is not found on Windows). It needs no
// stand: `run` without -scenario is a usage error decided before any HTTP call.
func TestCLI_BuildProducesRunnableBinary(t *testing.T) {
	bin := cliBuild(t)
	if runtime.GOOS == "windows" && filepath.Ext(bin) != ".exe" {
		t.Fatalf("built %q without the .exe suffix", bin)
	}
	err := exec.Command(bin, "run").Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 64 {
		t.Fatalf("running %s: %v, want exit 64 (USAGE_ERROR)", bin, err)
	}
}

func TestCLI_FR14_ExitCodesAgainstStand(t *testing.T) {
	bin := cliBuild(t)
	passPath := cliScenario(t, "pass", scenarioJSON("cli-pass", slowDecoy("d1", 50)))
	slowPath := cliScenario(t, "slow", scenarioJSON("cli-slow", slowDecoy("d1", 2500)))

	expect := func(t *testing.T, code int, out cliOutput, stderr string, wantCode int, wantResult string) {
		t.Helper()
		if code != wantCode || out.Result != wantResult {
			t.Fatalf("exit %d %s, want %d %s\nresult: %+v\nstderr:\n%s", code, out.Result, wantCode, wantResult, out, stderr)
		}
	}

	t.Run("ORIGINAL_FAILURE exits 10", func(t *testing.T) {
		code, out, stderr := cliRun(t, bin, "../../config/scenario.example.json")
		expect(t, code, out, stderr, 10, "VIOLATION")
		if out.Outcome != "ORIGINAL_FAILURE" || !strings.Contains(out.StopReason, "expected 1, actual 2") {
			t.Fatalf("got %+v", out)
		}
	})
	t.Run("PASS exits 0", func(t *testing.T) {
		code, out, stderr := cliRun(t, bin, passPath)
		expect(t, code, out, stderr, 0, "PASS")
	})
	t.Run("OTHER_FAILURE exits 11", func(t *testing.T) {
		e := func(id string, attempt int) iv {
			return iv{ID: id, Target: "payments", Path: "/charge", Attempt: attempt, Action: map[string]any{"type": "http_error", "status_code": 503}}
		}
		code, out, stderr := cliRun(t, bin, cliScenario(t, "other", scenarioJSON("cli-other", e("e1", 1), e("e2", 2))))
		expect(t, code, out, stderr, 11, "OTHER_FAILURE")
	})
	t.Run("TIMEOUT exits 12", func(t *testing.T) {
		// DEMO-63: the checkout really exceeds the controller's 15 s deadline (orders'
		// final write waits on a row lock, see timeout_test.go).
		lock := armSlowCheckout(t)
		code, out, stderr := cliRun(t, bin, cliScenario(t, "timeout", timeoutScenario("cli-timeout")))
		expect(t, code, out, stderr, 12, "TIMEOUT")
		if out.State != "COMPLETED" || out.Outcome != "TIMEOUT" || out.DeadlineExceeded || out.Cancel != nil {
			t.Fatalf("got %+v", out)
		}
		if lt := lock.finish(t, out.RunID); lt.waiting.IsZero() || lt.gaveUp.IsZero() {
			t.Fatal("orders' final write was not seen waiting for the lock and being abandoned at the deadline")
		}
		if st := testapp(t, "select status from orders where order_id = '"+out.RunID+"'"); st != "pending" {
			t.Fatalf("orders' final write of the timed-out run landed: status %q", st)
		}
		if got := fenceState(t); got != "sealed,"+out.RunID {
			t.Fatalf("fence after the timed-out run = %s", got)
		}
		code, out, stderr = cliRun(t, bin, passPath)
		expect(t, code, out, stderr, 0, "PASS")
		onlyOwnRows(t, out.RunID)
	})
	t.Run("INAPPLICABLE exits 13", func(t *testing.T) {
		never := drop("fault-1")
		never.Attempt = 7
		code, out, stderr := cliRun(t, bin, cliScenario(t, "inapp", scenarioJSON("cli-inapp", never)))
		expect(t, code, out, stderr, 13, "INAPPLICABLE")
	})
	t.Run("externally cancelled run exits 14", func(t *testing.T) {
		p := cliStart(t, bin, slowPath)
		runID := p.waitCreated(t)
		// Cancel through the same controller URL the CLI under test uses.
		resp, err := http.Post(cliBaseURL()+"/api/runs/"+runID+"/cancel", "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		if resp.StatusCode != 200 || body["status"] != "cancel_requested" {
			t.Fatalf("cancel: %d %v", resp.StatusCode, body)
		}
		code, out := p.wait(t)
		expect(t, code, out, p.stderrText(), 14, "CANCELLED")
	})
	t.Run("unreachable controller exits 21", func(t *testing.T) {
		code, out, stderr := cliRun(t, bin, passPath, "-base-url", "http://127.0.0.1:1")
		expect(t, code, out, stderr, 21, "CONTROLLER_ERROR")
	})
	t.Run("deadline exits 22, cancels the run and leaves the stand usable", func(t *testing.T) {
		code, out, stderr := cliRun(t, bin, slowPath, "-timeout", "1s")
		expect(t, code, out, stderr, 22, "WAIT_TIMEOUT")
		if !out.DeadlineExceeded || out.Cancel == nil || !out.Cancel.TerminalStateObserved || out.State != "CANCELLED" {
			t.Fatalf("cancellation not confirmed: %+v %+v", out, out.Cancel)
		}
		code, out, stderr = cliRun(t, bin, passPath)
		expect(t, code, out, stderr, 0, "PASS")
	})
	t.Run("invalid scenario exits 65 without touching the stand", func(t *testing.T) {
		code, out, stderr := cliRun(t, bin, cliScenario(t, "bad", []byte(`{"schema_version": 1, "id": "x"}`)))
		expect(t, code, out, stderr, 65, "INVALID_SCENARIO")
	})
	t.Run("interrupt exits 130 and cancels the run", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("needs POSIX signals")
		}
		p := cliStart(t, bin, slowPath)
		p.waitCreated(t)
		if err := p.cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		code, out := p.wait(t)
		expect(t, code, out, p.stderrText(), 130, "INTERRUPTED")
		if out.Cancel == nil || out.Cancel.Reason != "interrupt" || !out.Cancel.TerminalStateObserved {
			t.Fatalf("cancellation not confirmed: %+v", out.Cancel)
		}
	})
	t.Run("busy stand is waited for, not failed", func(t *testing.T) {
		first := cliStart(t, bin, slowPath)
		first.waitCreated(t)
		code, out, stderr := cliRun(t, bin, passPath)
		expect(t, code, out, stderr, 0, "PASS")
		if !strings.Contains(stderr, "stand busy") {
			t.Logf("second CLI never saw 409 STAND_BUSY (the first run may have finished first); stderr:\n%s", stderr)
		}
		code, out = first.wait(t)
		expect(t, code, out, first.stderrText(), 0, "PASS")
	})
}

// TestCLI_InfraErrorExitCode stops the inventory service so the reset health check
// fails (FR02 -> INFRA_ERROR), then restarts it. Disruptive: opt in explicitly.
func TestCLI_InfraErrorExitCode(t *testing.T) {
	if os.Getenv("REPRO_CLI_DISRUPTIVE") != "1" {
		t.Skip("stops a stand service; set REPRO_CLI_DISRUPTIVE=1 to run")
	}
	bin := cliBuild(t)
	passPath := cliScenario(t, "pass", scenarioJSON("cli-pass", slowDecoy("d1", 50)))
	compose := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("docker", append([]string{"compose", "-f", "../../deploy/docker-compose.yml"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("docker compose %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// Only ever touch the ReproService project's own inventory container.
	id := compose("ps", "-q", "inventory")
	if id == "" {
		t.Fatal("inventory container of the reproservice compose project is not running")
	}
	label, err := exec.Command("docker", "inspect", "--format", `{{index .Config.Labels "com.docker.compose.project"}}`, id).Output()
	if err != nil || strings.TrimSpace(string(label)) != "reproservice" {
		t.Fatalf("container %s is not part of the reproservice project (%q, %v)", id, label, err)
	}
	// Registered before the stop, so the service is restarted even if the stop fails
	// half-way or any later assertion fails.
	t.Cleanup(func() {
		compose("start", "inventory")
		// The stand is healthy again once a plain run passes.
		deadline := time.Now().Add(90 * time.Second)
		for {
			code, _, _ := cliRun(t, bin, passPath, "-timeout", "60s")
			if code == 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("stand did not recover after restarting inventory (last exit %d)", code)
				return
			}
			time.Sleep(2 * time.Second)
		}
	})
	compose("stop", "inventory")
	code, out, stderr := cliRun(t, bin, passPath)
	if code != 20 || out.Result != "INFRA_ERROR" || out.State != "INFRA_ERROR" {
		t.Fatalf("exit %d %+v\nstderr:\n%s", code, out, stderr)
	}
	t.Logf("exit %d, result %s, state %s, stop_reason %q", code, out.Result, out.State, out.StopReason)
}
