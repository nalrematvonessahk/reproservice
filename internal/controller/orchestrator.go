package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"reproservice/internal/oracle"
	"reproservice/internal/reducer"
	"reproservice/internal/runner"
	"reproservice/internal/schema"
)

// The orchestrator depends on these narrow interfaces so the lifecycle, classification
// and reduction logic can be unit-tested without Docker. The concrete store, runner,
// oracle, ProxyClient and WorkloadClient satisfy them.
type runStore interface {
	CreateRun(ctx context.Context, run *schema.Run) (bool, error)
	UpdateState(ctx context.Context, runID string, to schema.RunState) error
	SetOutcome(ctx context.Context, runID string, outcome schema.Outcome, stopReason string) error
	SetInfraError(ctx context.Context, runID, reason string) error
	InsertAssertion(ctx context.Context, runID string, a schema.Assertion) error
	InsertCandidate(ctx context.Context, candidateID, reductionID, runID string, interventionIDs []string, outcome schema.Outcome, accepted bool, confirmations int) error
	SaveReduction(ctx context.Context, r schema.Reduction) error
	SetCandidateDecision(ctx context.Context, reductionID string, interventionIDs []string, accepted bool, confirmations int) error
}

// resetter owns the test-app database: the per-run reset and the run fence (DEMO-74).
type resetter interface {
	// Reset restores the seed state and admits runID as the only execution that may
	// write to the test-app tables.
	Reset(ctx context.Context, runID string) error
	// Seal stops runID's writes: once it returns, none can commit.
	Seal(ctx context.Context, runID string) error
	// SealAll seals whichever run is admitted (recovery).
	SealAll(ctx context.Context) error
}

type invariantChecker interface {
	Check(ctx context.Context, invariantID, orderID string) (schema.Assertion, error)
}

type proxyAPI interface {
	Activate(ctx context.Context, runID string, interventions []schema.Intervention) error
	Settle(ctx context.Context, runID string, timeout time.Duration) (ProxySettle, error)
	Finish(ctx context.Context, runID string) (ProxyFinish, error)
	AbortActive(ctx context.Context) (endedRun string, pending int, err error)
}

type sutAPI interface {
	Execute(ctx context.Context, runID, logicalOperation string) error
}

var (
	_ resetter         = (*runner.Runner)(nil)
	_ invariantChecker = (*oracle.Oracle)(nil)
	_ proxyAPI         = (*ProxyClient)(nil)
	_ sutAPI           = (*WorkloadClient)(nil)
)

// defaultCheckoutTimeout bounds one execution of the scenario's business operation;
// exceeding it yields TIMEOUT (never ORIGINAL_FAILURE).
const defaultCheckoutTimeout = 15 * time.Second

// Orchestrator drives the run state machine described in docs/07-architecture.md,
// composing the runner (reset/health), proxy (fault injection scoping), the demo SUT
// (via WorkloadClient) and the oracle (invariant check). Only one run may occupy the stand
// at a time -- NFR: a concurrent run against a busy stand gets 409.
type Orchestrator struct {
	store  runStore
	runner resetter
	oracle invariantChecker
	proxy  proxyAPI
	sut    sutAPI
	busy   atomic.Bool
	log    *slog.Logger

	checkoutTimeout time.Duration

	// needsRecovery is set when the stand's state is not known to be safe: at start
	// (a previous controller may have stopped mid-run) and whenever ending a run did
	// not complete (proxy unreachable, requests still in flight, fence not sealed). The
	// next execution then recovers the stand before its reset, or fails as INFRA_ERROR.
	needsRecovery atomic.Bool

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func NewOrchestrator(st runStore, rn resetter, or invariantChecker, px proxyAPI, sut sutAPI) *Orchestrator {
	o := &Orchestrator{store: st, runner: rn, oracle: or, proxy: px, sut: sut, log: slog.Default(),
		checkoutTimeout: defaultCheckoutTimeout, cancels: map[string]context.CancelFunc{}}
	o.needsRecovery.Store(true)
	return o
}

// endBound bounds each database step of ending or recovering a run (the fence lock
// timeout is 5 s); it runs detached from the run's context, so a cancelled run is still
// cleaned up, but never unboundedly.
const endBound = 10 * time.Second

// settleTimeout is how long the controller waits, after the checkout returned, for the
// run's requests still in flight in the proxy (e.g. a delayed request whose caller gave
// up) to complete. It equals the checkout timeout: every such request was admitted
// while the checkout ran, so a run whose side effects take longer than its whole
// checkout window to land cannot be judged; it becomes INFRA_ERROR, never a verdict.
func (o *Orchestrator) settleTimeout() time.Duration { return o.checkoutTimeout }

// recoverStand ends anything a previous execution left behind -- an active proxy run,
// requests still in flight, an open fence -- before a new run is admitted.
func (o *Orchestrator) recoverStand(ctx context.Context) error {
	if !o.needsRecovery.Load() {
		return nil
	}
	ended, pending, err := o.proxy.AbortActive(ctx)
	if err != nil {
		return err
	}
	if pending > 0 {
		return fmt.Errorf("%d proxied requests of an earlier run are still in flight", pending)
	}
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endBound)
	defer cancel()
	if err := o.runner.SealAll(bctx); err != nil {
		return err
	}
	if ended != "" {
		o.log.Info("recovery ended leftover proxy run", "run_id", ended)
	}
	o.needsRecovery.Store(false)
	return nil
}

// runEnd ends one admitted run exactly once: the proxy scope (if it was activated) and
// the database fence. It never uses the run's own context for cleanup, so cancellation
// cannot skip it.
type runEnd struct {
	o         *Orchestrator
	runID     string
	activated bool
	done      bool
}

// abort stops everything of the run still in flight and seals the fence. The error
// reports a stand that could not be made safe (the next execution recovers first).
func (e *runEnd) abort(ctx context.Context) (ProxyFinish, error) {
	e.done = true
	var fin ProxyFinish
	var errs []error
	if e.activated {
		var err error
		fin, err = e.o.proxy.Finish(context.WithoutCancel(ctx), e.runID)
		switch {
		case err != nil:
			errs = append(errs, err)
		case fin.Pending > 0:
			errs = append(errs, fmt.Errorf("%d requests of run %s still in flight after it ended", fin.Pending, e.runID))
		}
	}
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endBound)
	defer cancel()
	if err := e.o.runner.Seal(bctx, e.runID); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		e.o.needsRecovery.Store(true)
		return fin, fmt.Errorf("end run: %w", errors.Join(errs...))
	}
	return fin, nil
}

// settle ends a run whose operation returned: it waits (bounded) until no request of
// the run is in flight, then ends the scope and seals the fence, so the oracle reads
// the run's final state. It fails -- and the run must not get a verdict -- if the run
// did not settle in time, if a request arrived after the operation ended, or if an
// upstream call ended without a known outcome. ctx cancellation abandons the wait.
func (e *runEnd) settle(ctx context.Context) (ProxyFinish, error) {
	st, serr := e.o.proxy.Settle(ctx, e.runID, e.o.settleTimeout())
	fin, aerr := e.abort(ctx)
	if aerr != nil {
		return fin, aerr
	}
	if err := ctx.Err(); err != nil {
		return fin, err
	}
	if serr != nil {
		return fin, fmt.Errorf("settlement failed: %w", serr)
	}
	if !st.Settled {
		return fin, fmt.Errorf("settlement incomplete: %d requests of the run were still in flight %s after the checkout returned; the run was ended and sealed, its side effects are unknown", st.Pending, e.o.settleTimeout())
	}
	if n := st.LateRejected + fin.LateRejected; n > 0 {
		return fin, fmt.Errorf("settlement incomplete: %d requests of the run arrived after its checkout returned and were rejected", n)
	}
	if n := fin.Ambiguous; n > 0 {
		return fin, fmt.Errorf("settlement incomplete: %d upstream calls of the run ended without a known outcome", n)
	}
	return fin, nil
}

// abortIfOpen is the safety net for early returns.
func (e *runEnd) abortIfOpen(ctx context.Context) {
	if e.done {
		return
	}
	if _, err := e.abort(ctx); err != nil {
		e.o.log.Error("ending run failed", "run_id", e.runID, "err", err)
	}
}

// TryAcquire atomically claims the stand for the caller, or reports false if another
// run already holds it. The API layer calls this synchronously -- before creating a
// run row or returning a response -- so two concurrent POST /api/runs cannot both
// receive 202 (a non-atomic "check then decide later" sequence would race, since
// ExecuteRun's own acquisition happens in a separate goroutine after the HTTP
// response has already been written).
func (o *Orchestrator) TryAcquire() bool { return o.busy.CompareAndSwap(false, true) }

// Release gives the stand back up. Callers that fail to start a run after a
// successful TryAcquire (e.g. the DB insert failed) must call this themselves;
// ExecuteRun releases on its own once the run it was given finishes.
func (o *Orchestrator) Release() { o.busy.Store(false) }

// registerCancel makes id cancellable via Cancel until the returned func is called.
func (o *Orchestrator) registerCancel(id string, cancel context.CancelFunc) (unregister func()) {
	o.mu.Lock()
	o.cancels[id] = cancel
	o.mu.Unlock()
	return func() {
		o.mu.Lock()
		delete(o.cancels, id)
		o.mu.Unlock()
		cancel()
	}
}

// Cancel stops new work for an in-flight run or reduction; FR09 requires this to
// prevent new candidates and result in CANCELLED, never PASS. It reports false when
// nothing with that ID is currently in flight (already finished or never started).
func (o *Orchestrator) Cancel(runID string) bool {
	o.mu.Lock()
	cancel, ok := o.cancels[runID]
	o.mu.Unlock()
	if !ok {
		return false
	}
	cancel()
	return true
}

// ExecuteRun drives a top-level run (the one returned to the API caller) through
// RESETTING -> READY -> RUNNING -> ASSERTING -> COMPLETED/INFRA_ERROR/CANCELLED. It
// runs in its own goroutine; callers observe progress via GET /api/runs/{id}.
// The caller must already hold the stand (via a successful TryAcquire) before
// starting this goroutine; ExecuteRun releases it when the run finishes.
func (o *Orchestrator) ExecuteRun(run *schema.Run, sc *schema.Scenario) {
	ctx, cancel := context.WithCancel(context.Background())
	o.runRegistered(ctx, o.registerCancel(run.RunID, cancel), run, sc)
}

// StartRun registers the run's cancel function BEFORE returning and then executes the
// run in its own goroutine. Registering synchronously closes the window in which a
// POST /cancel arriving right after the 202 would find nothing to cancel (FR09).
// The caller must hold the stand (TryAcquire).
func (o *Orchestrator) StartRun(run *schema.Run, sc *schema.Scenario) {
	ctx, cancel := context.WithCancel(context.Background())
	unregister := o.registerCancel(run.RunID, cancel)
	go o.runRegistered(ctx, unregister, run, sc)
}

func (o *Orchestrator) runRegistered(ctx context.Context, unregister func(), run *schema.Run, sc *schema.Scenario) {
	defer o.Release()
	defer unregister()

	outcome, detail, err := o.executeOnce(ctx, run.RunID, sc, run.ActiveIDs)
	finalCtx := context.Background() // the run's own ctx may already be cancelled
	if err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			o.store.UpdateState(finalCtx, run.RunID, schema.StateCancelled)
			return
		}
		o.log.Error("run failed", "run_id", run.RunID, "err", err)
		o.store.SetInfraError(finalCtx, run.RunID, err.Error())
		return
	}
	if err := o.store.SetOutcome(finalCtx, run.RunID, outcome, detail); err != nil {
		o.log.Error("persist outcome failed", "run_id", run.RunID, "err", err)
	}
}

// executeOnce performs exactly one reset+run+assert cycle for the given intervention
// subset and returns the resulting Outcome (plus a human-readable detail for
// non-obvious outcomes). It is reused both for the top-level run and for every
// reduction candidate (docs/07-architecture.md "Reduction": reset, the scenario and
// the oracle for each candidate).
//
// Any returned error is an infrastructure/cancellation problem and must never be
// interpreted as a verdict about the bug under test.
func (o *Orchestrator) executeOnce(ctx context.Context, runID string, sc *schema.Scenario, activeIDs []string) (schema.Outcome, string, error) {
	if err := o.store.UpdateState(ctx, runID, schema.StateResetting); err != nil {
		return "", "", fmt.Errorf("-> RESETTING: %w", err)
	}
	// DEMO-74: never admit a run into a stand whose previous run was not ended safely.
	if err := o.recoverStand(ctx); err != nil {
		return "", "", fmt.Errorf("stand recovery failed, run not admitted: %w", err)
	}
	// FR02: a failed reset aborts here -- no proxy activation, no checkout, no oracle.
	if err := o.runner.Reset(ctx, runID); err != nil {
		o.needsRecovery.Store(true) // the fence may admit runID (e.g. failed verification)
		return "", "", fmt.Errorf("reset failed: %w", err)
	}
	// The database now admits runID. Every path below ends the run (proxy scope and
	// fence) exactly once; the deferred call is the safety net for early returns.
	end := &runEnd{o: o, runID: runID}
	defer end.abortIfOpen(ctx)

	if err := o.store.UpdateState(ctx, runID, schema.StateReady); err != nil {
		return "", "", fmt.Errorf("-> READY: %w", err)
	}

	active := interventionsByID(sc.Interventions, activeIDs)
	if err := o.proxy.Activate(ctx, runID, active); err != nil {
		// The proxy may have activated the run even though the call failed (e.g. the
		// answer was lost): recover the stand before the next run, or every later
		// activation would meet a stale active run.
		o.needsRecovery.Store(true)
		return "", "", fmt.Errorf("activate proxy: %w", err)
	}
	end.activated = true

	if err := o.store.UpdateState(ctx, runID, schema.StateRunning); err != nil {
		return "", "", fmt.Errorf("-> RUNNING: %w", err)
	}

	// The run id is the correlation key: the workload writes it into the rows of this
	// run, the fence admits it and the oracle queries by it.
	timedOut, checkoutErr := o.runCheckout(ctx, runID, logicalOperationOf(sc))
	if err := ctx.Err(); err != nil {
		return "", "", err // cancelled while the scenario was running (the deferred abort ends it)
	}

	// The run ends before the oracle reads anything: after a timeout everything still
	// in flight is stopped (the outcome is TIMEOUT whatever the oracle sees); otherwise
	// the run must first settle, so the oracle never judges unsettled side effects.
	var fin ProxyFinish
	var err error
	if timedOut {
		fin, err = end.abort(ctx)
	} else {
		fin, err = end.settle(ctx)
	}
	if err != nil {
		return "", "", err
	}

	if err := o.store.UpdateState(ctx, runID, schema.StateAsserting); err != nil {
		return "", "", fmt.Errorf("-> ASSERTING: %w", err)
	}

	assertion, err := o.oracle.Check(ctx, sc.InvariantID, runID)
	if err != nil {
		return "", "", fmt.Errorf("oracle check: %w", err)
	}
	o.store.InsertAssertion(ctx, runID, assertion)
	if assertion.InfraError {
		return "", "", fmt.Errorf("oracle reported an infra error, not a verdict")
	}

	outcome, detail := classify(checkoutErr, timedOut, assertion, activeIDs, fin.Fired, fin.Blocked)
	return outcome, detail, nil
}

// classify maps one observed execution to an Outcome. Precedence matters and is part
// of the contract (docs/07-architecture.md, FR03/FR06):
//
//  1. TIMEOUT          -- the operation did not finish in time; this is never the
//     original failure, even if a duplicate charge happened to land (the verification
//     the original failure requires was not completed within the window).
//  2. INAPPLICABLE     -- an activated intervention matched zero or several events, so
//     the scenario did not execute as defined (FR03).
//  3. ORIGINAL_FAILURE -- the oracle verified the business invariant was violated the
//     original way (its catalog direction, e.g. a duplicate charge).
//  4. OTHER_FAILURE    -- the operation failed, or the invariant was violated some other
//     way (e.g. no charge at all); not the bug being reproduced.
//  5. PASS             -- operation succeeded and the invariant holds.
func classify(checkoutErr error, timedOut bool, a schema.Assertion, activeIDs []string, fired, blocked map[string]int) (schema.Outcome, string) {
	if timedOut {
		return schema.OutcomeTimeout, "checkout did not complete within the timeout"
	}
	ids := append([]string{}, activeIDs...)
	sort.Strings(ids)
	for _, id := range ids {
		if n := fired[id]; n != 1 {
			return schema.OutcomeInapplicable, fmt.Sprintf("intervention %s matched %d events (expected exactly 1)", id, n)
		}
	}
	// FR13: the request matched, but its predecessor had not executed, so the proxy
	// released it without the fault -- the scenario did not run in the defined order.
	for _, id := range ids {
		if blocked[id] > 0 {
			return schema.OutcomeInapplicable, fmt.Sprintf("intervention %s was not applied: its predecessor (depends_on) did not execute first", id)
		}
	}
	if a.Violated && a.Kind != schema.ViolationOther {
		return schema.OutcomeOriginalFailure, fmt.Sprintf("%s violated: expected %s, actual %s", a.InvariantID, a.Expected, a.Actual)
	}
	if a.Violated {
		return schema.OutcomeOtherFailure, fmt.Sprintf("%s violated differently from the original failure (%s): expected %s, actual %s", a.InvariantID, deviation(a), a.Expected, a.Actual)
	}
	if checkoutErr != nil {
		// The checkout call itself failed for a reason unrelated to the invariant under
		// test (e.g. inventory down) -- a different failure, not the one being reproduced.
		return schema.OutcomeOtherFailure, "checkout failed: " + checkoutErr.Error()
	}
	return schema.OutcomePass, ""
}

// deviation names which side of the expected value the actual one landed on, for the
// run detail. Values that are not integers (none today) are described neutrally.
func deviation(a schema.Assertion) string {
	exp, err1 := strconv.Atoi(a.Expected)
	act, err2 := strconv.Atoi(a.Actual)
	switch {
	case err1 != nil || err2 != nil:
		return "unexpected value"
	case act < exp:
		return "below expected"
	default:
		return "above expected"
	}
}

// runCheckout runs the scenario's business operation under checkoutTimeout. timedOut
// is true only when the timeout (not a parent cancellation) ended the call. The
// request context is cancelled on return so no request outlives the run.
func (o *Orchestrator) runCheckout(ctx context.Context, runID, logicalOperation string) (timedOut bool, err error) {
	cctx, cancel := context.WithTimeout(ctx, o.checkoutTimeout)
	defer cancel()
	err = o.sut.Execute(cctx, runID, logicalOperation)
	if err == nil {
		return false, nil
	}
	if ctx.Err() != nil {
		return false, err // parent cancelled: the caller handles cancellation
	}
	return isTimeout(err) || errors.Is(cctx.Err(), context.DeadlineExceeded), err
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// logicalOperationOf returns the logical_operation shared by a scenario's
// interventions. This demo's scenarios all target one business operation per
// scenario, so the first intervention's value is authoritative.
func logicalOperationOf(sc *schema.Scenario) string {
	if len(sc.Interventions) == 0 {
		return sc.ID
	}
	return sc.Interventions[0].Selector.LogicalOperation
}

func interventionsByID(all []schema.Intervention, ids []string) []schema.Intervention {
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	out := make([]schema.Intervention, 0, len(ids))
	for _, iv := range all {
		if set[iv.ID] {
			out = append(out, iv)
		}
	}
	return out
}

// validCandidate implements the shared explicit-prerequisite check (ADR-005): a
// candidate is valid only if every intervention it contains has all of its declared
// depends_on prerequisites in the candidate too. It is applied identically to all
// algorithms; observed trace links are never used here.
func validCandidate(sc *schema.Scenario) func([]string) bool {
	deps := dependsOf(sc)
	return func(ids []string) bool {
		in := make(map[string]bool, len(ids))
		for _, id := range ids {
			in[id] = true
		}
		for _, id := range ids {
			for _, d := range deps[id] {
				if !in[d] {
					return false
				}
			}
		}
		return true
	}
}

// dependsOf is the single source of the explicit prerequisite data used both for
// candidate validity and for dependency-aware ordering (ADR-005).
func dependsOf(sc *schema.Scenario) map[string][]string {
	deps := make(map[string][]string, len(sc.Interventions))
	for _, iv := range sc.Interventions {
		deps[iv.ID] = iv.DependsOn
	}
	return deps
}

// Reduce runs one reduction of parent's interventions with the chosen algorithm and
// persists the outcome (FR08). The caller must hold the stand (TryAcquire). While it
// runs, Cancel(parent.RunID) stops further candidates (FR09); the best candidate
// confirmed so far is still reported, with stop_reason CANCELLED.
func (o *Orchestrator) Reduce(ctx context.Context, parent *schema.Run, sc *schema.Scenario, algo reducer.Algorithm) (*schema.Reduction, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer o.registerCancel(parent.RunID, cancel)()

	budget := reducer.Budget{MaxRuns: sc.Budget.Runs, MaxDuration: time.Duration(sc.Budget.Seconds) * time.Second}.Clamp()
	rec := schema.Reduction{
		ReductionID: newID("red"), RunID: parent.RunID, Algorithm: string(algo), State: "RUNNING",
		Accepted: parent.ActiveIDs, MaxRuns: budget.MaxRuns, MaxSeconds: int(budget.MaxDuration / time.Second),
	}
	if err := o.store.SaveReduction(ctx, rec); err != nil {
		return nil, fmt.Errorf("persist reduction: %w", err)
	}

	opts := reducer.Options{Valid: validCandidate(sc)}
	if algo == reducer.AlgoDependencyAware {
		opts.Order = reducer.LeafFirstOrder(dependsOf(sc))
	}

	exec := &candidateExecutor{o: o, scenario: sc, versionID: parent.VersionID, parentRunID: parent.RunID, reductionID: rec.ReductionID}
	res, err := reducer.ReduceWithOptions(ctx, exec, parent.ActiveIDs, algo, budget, opts)
	if err != nil {
		return nil, err
	}

	// Persist the per-candidate verdicts (candidates.accepted / confirmations). Bounded
	// and detached from cancellation: a cancelled reduction still records what it decided.
	bk, done := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingTimeout)
	defer done()
	for _, d := range res.Decisions {
		if err := o.store.SetCandidateDecision(bk, rec.ReductionID, d.Candidate, d.Accepted, d.Confirmations); err != nil {
			o.log.Error("persist candidate decision failed", "reduction_id", rec.ReductionID, "err", err)
		}
	}

	rec.State = "COMPLETED"
	rec.Accepted = res.Accepted
	rec.Confirmed = res.Confirmed
	rec.OneMinimal = res.OneMinimal
	rec.Unstable = res.Unstable
	rec.RunsUsed = res.RunsUsed
	rec.ConfirmationRuns = res.ConfirmationRuns
	rec.CacheHits = res.CacheHits
	rec.SkippedInvalid = res.SkippedInvalid
	rec.StopReason = string(res.StopReason)
	rec.Error = res.Error
	rec.DurationMs = res.Duration.Milliseconds()
	if err := o.store.SaveReduction(context.Background(), rec); err != nil {
		o.log.Error("persist reduction failed", "reduction_id", rec.ReductionID, "err", err)
	}
	return &rec, nil
}

// candidateExecutor adapts the orchestrator to reducer.Executor for one reduction run.
type candidateExecutor struct {
	o           *Orchestrator
	scenario    *schema.Scenario
	versionID   string
	parentRunID string
	reductionID string
	seq         int
}

func (c *candidateExecutor) Execute(ctx context.Context, interventionIDs []string) (reducer.Outcome, error) {
	c.seq++
	// Unique per reduction: reducing the same run again must not collide with (and
	// reuse the terminal state of) candidate runs from an earlier reduction.
	candidateRunID := fmt.Sprintf("%s-%s-c%d", c.parentRunID, c.reductionID, c.seq)
	run := &schema.Run{
		RunID: candidateRunID, ScenarioID: c.scenario.ID, VersionID: c.versionID,
		IdempotencyKey: candidateRunID, State: schema.StateValidating, ActiveIDs: interventionIDs,
		ReductionID: c.reductionID,
	}
	if _, err := c.o.store.CreateRun(ctx, run); err != nil {
		return "", err
	}
	// Bookkeeping after the execution must still be recorded when ctx is already
	// cancelled (cancel / wall-clock budget), but it is bounded so a stalled
	// metadata DB cannot hold the stand past the NFR06 budget or ignore Cancel.
	bg, done := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingTimeout)
	defer done()
	outcome, detail, err := c.o.executeOnce(ctx, candidateRunID, c.scenario, interventionIDs)
	if err != nil {
		if ctx.Err() != nil {
			// Cancelled or out of wall-clock budget mid-candidate: not an infra failure.
			c.o.store.UpdateState(bg, candidateRunID, schema.StateCancelled)
			return "", err
		}
		c.o.store.SetInfraError(bg, candidateRunID, err.Error())
		return "", err
	}
	c.o.store.SetOutcome(bg, candidateRunID, outcome, detail)
	c.o.store.InsertCandidate(bg, candidateRunID, c.reductionID, c.parentRunID, interventionIDs, outcome, false, 0)
	return reducer.Outcome(outcome), nil
}

const bookkeepingTimeout = 10 * time.Second
