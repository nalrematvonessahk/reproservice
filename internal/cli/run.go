package cli

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"reproservice/internal/schema"
)

const (
	outputSchemaVersion = 1
	defaultBaseURL      = "http://127.0.0.1:7000"
	envBaseURL          = "REPRO_CONTROLLER_URL"
)

type options struct {
	scenarioPath   string
	baseURL        string
	timeout        time.Duration
	pollInterval   time.Duration
	requestTimeout time.Duration
	busyWait       time.Duration
}

// tunables are fixed bounds that are not exposed as flags; tests shorten them.
type tunables struct {
	cancelTimeout  time.Duration // bound on POST /cancel after the deadline or an interrupt
	graceWait      time.Duration // how long to wait for a terminal state after that request
	maxPollErrors  int           // consecutive transient polling failures tolerated
	createAttempts int           // POST /api/runs attempts when the outcome is unknown
}

var defaultTunables = tunables{cancelTimeout: 5 * time.Second, graceWait: 20 * time.Second, maxPollErrors: 3, createAttempts: 3}

// gracePollInterval caps the polling interval while waiting for a terminal state
// after a cancel request.
const gracePollInterval = 250 * time.Millisecond

// output is the single JSON document written to stdout.
type output struct {
	SchemaVersion    int         `json:"schema_version"`
	Tool             string      `json:"tool"`
	Result           Result      `json:"result"`
	ExitCode         int         `json:"exit_code"`
	Controller       string      `json:"controller,omitempty"`
	ScenarioFile     string      `json:"scenario_file,omitempty"`
	ScenarioID       string      `json:"scenario_id,omitempty"`
	VersionID        string      `json:"version_id,omitempty"`
	RunID            string      `json:"run_id,omitempty"`
	IdempotencyKey   string      `json:"idempotency_key,omitempty"`
	State            string      `json:"state,omitempty"`
	Outcome          string      `json:"outcome,omitempty"`
	StopReason       string      `json:"stop_reason,omitempty"`
	DeadlineExceeded bool        `json:"deadline_exceeded"`
	Cancel           *cancelInfo `json:"cancel"`
	Error            *errorInfo  `json:"error"`
	Warnings         []string    `json:"warnings,omitempty"`
	ElapsedMs        int64       `json:"elapsed_ms"`
}

// cancelInfo records what the CLI did after the deadline or an interrupt. It reports
// only what was observed: a terminal run state, never that the stand was released.
type cancelInfo struct {
	Reason                string `json:"reason"`           // "deadline" | "interrupt"
	Status                string `json:"status,omitempty"` // controller answer: cancel_requested | not_running
	Error                 string `json:"error,omitempty"`  // why the cancel request failed
	TerminalStateObserved bool   `json:"terminal_state_observed"`
}

type errorInfo struct {
	Kind          string `json:"kind"` // usage | scenario | transport | http | protocol | identity
	Op            string `json:"op,omitempty"`
	HTTPStatus    int    `json:"http_status,omitempty"`
	Code          string `json:"code,omitempty"`
	Message       string `json:"message"`
	CorrelationID string `json:"correlation_id,omitempty"`
}

// identityError: a response names a run, version or scenario that is not this invocation's.
type identityError struct {
	op  string
	msg string
}

func (e *identityError) Error() string { return e.op + ": " + e.msg }

// Run executes reprocli with args and returns the process exit code (see exitcode.go).
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runWith(ctx, args, stdout, stderr, defaultTunables)
}

// runWith executes one invocation and writes exactly one JSON document to stdout.
// ctx being cancelled means the process was interrupted (SIGINT/SIGTERM).
func runWith(ctx context.Context, args []string, stdout, stderr io.Writer, t tunables) int {
	start := time.Now()
	out := &output{SchemaVersion: outputSchemaVersion, Tool: "reprocli"}
	inv := &invocation{stderr: stderr, t: t, out: out}
	inv.execute(ctx, args)
	if out.Result == "" { // unreachable by construction; fail closed rather than exit 0
		inv.fail(ResultControllerError, &errorInfo{Kind: "internal", Message: "no result was determined"})
	}
	code := exitCodeOf(out.Result)
	out.ExitCode = code
	out.ElapsedMs = time.Since(start).Milliseconds()
	b, err := json.Marshal(out)
	if err == nil {
		_, err = stdout.Write(append(b, '\n'))
	}
	if err != nil {
		fmt.Fprintf(stderr, "reprocli: write result: %v\n", err)
	}
	return code
}

type invocation struct {
	stderr          io.Writer
	t               tunables
	opts            options
	cl              *client
	out             *output
	key             string
	createAmbiguous bool // a POST /api/runs attempt ended without a usable answer
}

func (in *invocation) logf(format string, a ...any) {
	fmt.Fprintf(in.stderr, "reprocli: "+format+"\n", a...)
}

func (in *invocation) warn(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	in.out.Warnings = append(in.out.Warnings, msg)
	in.logf("warning: %s", msg)
}

func (in *invocation) fail(res Result, ei *errorInfo) {
	in.out.Result = res
	in.out.Error = ei
	in.logf("%s: %s", res, ei.Message)
}

func (in *invocation) execute(parent context.Context, args []string) {
	opts, err := parseArgs(args, in.stderr)
	if err != nil {
		in.fail(ResultUsageError, &errorInfo{Kind: "usage", Message: err.Error()})
		return
	}
	in.opts = opts
	in.out.Controller = opts.baseURL
	in.out.ScenarioFile = opts.scenarioPath

	raw, sc, err := loadScenario(opts.scenarioPath)
	if err != nil {
		in.fail(ResultInvalidScenario, &errorInfo{Kind: "scenario", Message: err.Error()})
		return
	}
	in.out.ScenarioID = sc.ID
	in.cl = newClient(opts.baseURL, opts.requestTimeout)
	in.key = "reprocli-" + rand.Text()

	runCtx, cancel := context.WithTimeout(parent, opts.timeout)
	defer cancel()

	if err := in.cl.health(runCtx); err != nil {
		in.requestFailed(parent, runCtx, err)
		return
	}
	ver, err := in.cl.createVersion(runCtx, raw)
	if err != nil {
		var se *statusError
		if errors.As(err, &se) && se.status == http.StatusUnprocessableEntity && se.code == "INVALID_SCENARIO" {
			in.fail(ResultInvalidScenario, errInfo(err))
			return
		}
		in.requestFailed(parent, runCtx, err)
		return
	}
	if ver.ScenarioID != sc.ID {
		in.fail(ResultControllerError, errInfo(&identityError{op: "POST /api/scenarios",
			msg: fmt.Sprintf("controller stored scenario %q, but the file declares %q", ver.ScenarioID, sc.ID)}))
		return
	}
	in.out.VersionID = ver.VersionID
	in.logf("scenario %s stored as version %s", sc.ID, ver.VersionID)

	runID, replay, err := in.createRun(runCtx)
	if err != nil {
		if in.createAmbiguous {
			in.warn("run creation did not complete cleanly: a run may exist on the controller with idempotency key %s", in.key)
		}
		in.requestFailed(parent, runCtx, err)
		return
	}
	in.out.RunID = runID
	in.logf("run %s created (idempotency key %s)", runID, in.key)
	in.poll(parent, runCtx, replay)
}

// requestFailed classifies a failed request made before a run ID was known: the
// interrupt and the deadline take precedence over the error they caused.
func (in *invocation) requestFailed(parent, runCtx context.Context, err error) {
	switch {
	case parent.Err() != nil:
		in.out.Result = ResultInterrupted
		in.warn("interrupted during %s", opOf(err))
	case runCtx.Err() != nil:
		in.out.Result = ResultWaitTimeout
		in.out.DeadlineExceeded = true
		in.warn("deadline %s exceeded during %s", in.opts.timeout, opOf(err))
	default:
		in.fail(ResultControllerError, errInfo(err))
	}
}

// createRun posts the run, retrying 409 STAND_BUSY for up to -busy-wait and an
// ambiguous attempt (no complete response, or a success status with an unusable body)
// with the same idempotency key, so a run the controller did create is returned as a
// replay instead of started twice or left running unnoticed.
func (in *invocation) createRun(ctx context.Context) (string, *schema.Run, error) {
	const op = "POST /api/runs"
	var busySince time.Time
	ambiguousAttempts := 0
	for {
		in.out.IdempotencyKey = in.key
		runID, replay, err := in.cl.createRun(ctx, in.out.VersionID, in.key)
		if err == nil {
			if replay != nil {
				if err := in.checkIdentity(op, *replay, ""); err != nil {
					return "", nil, err
				}
				in.logf("controller returned the existing run %s for this idempotency key", replay.RunID)
			}
			return runID, replay, nil
		}
		var te *transportError
		var pe *protocolError
		var se *statusError
		ambiguous := errors.As(err, &te) || errors.As(err, &pe)
		if ambiguous {
			in.createAmbiguous = true
		}
		if ctx.Err() != nil {
			return "", nil, err
		}
		switch {
		case ambiguous:
			ambiguousAttempts++
			if ambiguousAttempts >= in.t.createAttempts {
				return "", nil, err
			}
			in.logf("run creation outcome unknown (%v); retrying with the same idempotency key", err)
		case errors.As(err, &se) && se.status == http.StatusConflict && se.code == "STAND_BUSY":
			if busySince.IsZero() {
				busySince = time.Now()
				in.logf("stand busy; retrying for up to %s", in.opts.busyWait)
			}
			if time.Since(busySince) >= in.opts.busyWait {
				return "", nil, fmt.Errorf("stand still busy after waiting %s: %w", in.opts.busyWait, err)
			}
		default:
			return "", nil, err
		}
		if !sleepCtx(ctx, in.opts.pollInterval) {
			return "", nil, &transportError{op: op, err: ctx.Err()}
		}
	}
}

// checkIdentity rejects a run record that is not the one this invocation created.
func (in *invocation) checkIdentity(op string, r schema.Run, wantRunID string) error {
	var bad []string
	switch {
	case r.RunID == "":
		bad = append(bad, "run_id is empty")
	case wantRunID != "" && r.RunID != wantRunID:
		bad = append(bad, fmt.Sprintf("run_id %q, expected %q", r.RunID, wantRunID))
	}
	if r.VersionID != in.out.VersionID {
		bad = append(bad, fmt.Sprintf("version_id %q, expected %q", r.VersionID, in.out.VersionID))
	}
	if r.ScenarioID != in.out.ScenarioID {
		bad = append(bad, fmt.Sprintf("scenario_id %q, expected %q", r.ScenarioID, in.out.ScenarioID))
	}
	if r.IdempotencyKey != in.key {
		bad = append(bad, fmt.Sprintf("idempotency_key %q, expected %q", r.IdempotencyKey, in.key))
	}
	if len(bad) > 0 {
		return &identityError{op: op, msg: "run does not belong to this invocation: " + strings.Join(bad, "; ")}
	}
	return nil
}

func (in *invocation) record(r schema.Run) {
	in.out.State = string(r.State)
	in.out.Outcome = string(r.Outcome)
	in.out.StopReason = r.StopReason
}

// poll follows the run until it is terminal, the deadline passes or the process is
// interrupted. first is the run already returned by an idempotent replay, if any.
func (in *invocation) poll(parent, runCtx context.Context, first *schema.Run) {
	const op = "GET /api/runs/{id}"
	next := first
	failures := 0
	var lastState schema.RunState
	for {
		if next == nil {
			r, err := in.cl.getRun(runCtx, in.out.RunID)
			switch {
			case err == nil:
				failures = 0
				next = &r
			case runCtx.Err() != nil:
				in.abort(parent)
				return
			case transientPollError(err) && failures < in.t.maxPollErrors:
				failures++
				in.logf("polling failed (%d of %d tolerated): %v", failures, in.t.maxPollErrors, err)
			default:
				in.fail(ResultControllerError, errInfo(err))
				return
			}
		}
		if next != nil {
			if parent.Err() != nil {
				// A signal arrived while this record was in flight. Interruption wins over
				// any verdict, exactly as in the grace window; abort re-reads the run.
				in.abort(parent)
				return
			}
			r := *next
			next = nil
			if err := in.checkIdentity(op, r, in.out.RunID); err != nil {
				in.fail(ResultControllerError, errInfo(err))
				return
			}
			in.record(r)
			res, terminal, err := classifyRun(r.State, r.Outcome)
			if err != nil {
				in.fail(ResultControllerError, &errorInfo{Kind: "protocol", Op: op, Message: err.Error()})
				return
			}
			if terminal {
				in.out.Result = res
				in.logf("run %s finished: state %s, outcome %s", r.RunID, r.State, orNone(string(r.Outcome)))
				return
			}
			if r.State != lastState {
				in.logf("run %s: %s", r.RunID, r.State)
				lastState = r.State
			}
		}
		if !sleepCtx(runCtx, in.opts.pollInterval) {
			in.abort(parent)
			return
		}
	}
}

// abort runs after the deadline or an interrupt while the run was not yet terminal.
// It asks the controller to cancel the run and waits a bounded time for a terminal
// state, using a context detached from the expired/cancelled one.
func (in *invocation) abort(parent context.Context) {
	id := in.out.RunID
	interrupted := parent.Err() != nil
	ci := &cancelInfo{Reason: "deadline"}
	if interrupted {
		ci.Reason = "interrupt"
		in.logf("interrupted: requesting cancellation of run %s", id)
	} else {
		in.out.DeadlineExceeded = true
		in.logf("deadline %s exceeded: requesting cancellation of run %s", in.opts.timeout, id)
	}
	in.out.Cancel = ci
	cleanup := context.WithoutCancel(parent)

	cctx, cdone := context.WithTimeout(cleanup, in.t.cancelTimeout)
	cr, err := in.cl.cancelRun(cctx, id)
	cdone()
	if err != nil {
		ci.Error = err.Error()
		in.logf("cancel request failed: %v", err)
	} else {
		ci.Status = cr.Status
		in.logf("cancel request answered: %s", cr.Status)
	}

	res, observed := in.awaitTerminal(cleanup)
	ci.TerminalStateObserved = observed
	if observed {
		in.logf("run %s reached terminal state %s", id, in.out.State)
	} else {
		in.warn("run %s was not observed in a terminal state within %s after the cancel request; it may still be running and occupying the stand", id, in.t.graceWait)
	}
	switch {
	case interrupted:
		in.out.Result = ResultInterrupted
	case observed && in.out.State == string(schema.StateCompleted):
		in.out.Result = res
		in.warn("deadline %s was exceeded, but the run completed with outcome %s before cancellation took effect; reporting that verdict", in.opts.timeout, in.out.Outcome)
	default:
		in.out.Result = ResultWaitTimeout
	}
}

// awaitTerminal polls for up to graceWait. It returns the run's classification and
// whether a consistent terminal state of this invocation's run was observed.
func (in *invocation) awaitTerminal(cleanup context.Context) (Result, bool) {
	const op = "GET /api/runs/{id}"
	gctx, done := context.WithTimeout(cleanup, in.t.graceWait)
	defer done()
	for {
		r, err := in.cl.getRun(gctx, in.out.RunID)
		if err == nil {
			if idErr := in.checkIdentity(op, r, in.out.RunID); idErr != nil {
				in.warn("ignoring run record after cancellation: %v", idErr)
				return "", false
			}
			res, terminal, cerr := classifyRun(r.State, r.Outcome)
			if cerr != nil {
				in.warn("inconsistent run record after cancellation: %v", cerr)
				return "", false
			}
			in.record(r)
			if terminal {
				return res, true
			}
		} else if gctx.Err() == nil {
			in.logf("polling after cancellation failed: %v", err)
		}
		// Capped so a long -poll-interval cannot skip the whole grace window.
		if !sleepCtx(gctx, min(in.opts.pollInterval, gracePollInterval)) {
			return "", false
		}
	}
}

func transientPollError(err error) bool {
	var te *transportError
	var se *statusError
	if errors.As(err, &te) {
		return true
	}
	// The controller reports any metadata-DB read failure as 404 RUN_NOT_FOUND
	// (api.go getRun), so a 404 for a run it just created is treated as transient.
	return errors.As(err, &se) && (se.status >= 500 || se.status == http.StatusNotFound)
}

func errInfo(err error) *errorInfo {
	ei := &errorInfo{Kind: "internal", Message: err.Error()}
	var se *statusError
	var te *transportError
	var pe *protocolError
	var ie *identityError
	switch {
	case errors.As(err, &se):
		ei.Kind, ei.Op, ei.HTTPStatus, ei.Code, ei.CorrelationID = "http", se.op, se.status, se.code, se.correlationID
	case errors.As(err, &te):
		ei.Kind, ei.Op = "transport", te.op
	case errors.As(err, &pe):
		ei.Kind, ei.Op = "protocol", pe.op
	case errors.As(err, &ie):
		ei.Kind, ei.Op = "identity", ie.op
	}
	return ei
}

func opOf(err error) string {
	if ei := errInfo(err); ei.Op != "" {
		return ei.Op
	}
	return err.Error()
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func loadScenario(path string) ([]byte, *schema.Scenario, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read scenario: %w", err)
	}
	// The same validation the controller applies on POST /api/scenarios (FR01).
	sc, err := schema.ParseScenario(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("scenario %s: %w", path, err)
	}
	return raw, sc, nil
}

const usageText = `usage: reprocli run -scenario PATH [flags]

Runs one scenario through the ReproService controller and exits with a code that
encodes the verdict. Run "reprocli run -h" for the flags; the exit codes and the JSON
result are documented in internal/cli/README.md.
`

func parseArgs(args []string, stderr io.Writer) (options, error) {
	var o options
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText)
		return o, errors.New(`missing command: expected "run"`)
	}
	switch args[0] {
	case "run":
	case "-h", "-help", "--help", "help":
		fmt.Fprint(stderr, usageText)
		return o, errors.New("help requested; no scenario was run")
	default:
		fmt.Fprint(stderr, usageText)
		return o, fmt.Errorf(`unknown command %q: expected "run"`, args[0])
	}
	base := os.Getenv(envBaseURL)
	if base == "" {
		base = defaultBaseURL
	}
	fs := flag.NewFlagSet("reprocli run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.scenarioPath, "scenario", "", "scenario JSON file (required)")
	fs.StringVar(&o.baseURL, "base-url", base, "controller base URL (default from $"+envBaseURL+")")
	fs.DurationVar(&o.timeout, "timeout", 120*time.Second, "deadline for creating and finishing the run; cancellation cleanup after it is bounded separately")
	fs.DurationVar(&o.pollInterval, "poll-interval", 500*time.Millisecond, "interval between run status polls and busy retries")
	fs.DurationVar(&o.requestTimeout, "request-timeout", 10*time.Second, "bound on each HTTP request")
	fs.DurationVar(&o.busyWait, "busy-wait", 60*time.Second, "how long to retry 409 STAND_BUSY (0 = do not retry)")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return o, errors.New("help requested; no scenario was run")
		}
		return o, err
	}
	switch {
	case fs.NArg() > 0:
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	case o.scenarioPath == "":
		return o, errors.New("-scenario is required")
	case o.timeout <= 0:
		return o, errors.New("-timeout must be > 0")
	case o.pollInterval <= 0:
		return o, errors.New("-poll-interval must be > 0")
	case o.requestTimeout <= 0:
		return o, errors.New("-request-timeout must be > 0")
	case o.busyWait < 0:
		return o, errors.New("-busy-wait must be >= 0")
	}
	if err := validateBaseURL(o.baseURL); err != nil {
		return o, err
	}
	return o, nil
}

func validateBaseURL(s string) error {
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("-base-url: %v", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("-base-url %q: scheme must be http or https", s)
	}
	if u.Host == "" {
		return fmt.Errorf("-base-url %q: missing host", s)
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("-base-url %q: must not contain credentials, a query or a fragment", s)
	}
	return nil
}
