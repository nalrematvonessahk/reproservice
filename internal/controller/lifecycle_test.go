package controller

// DEMO-74: how a run ends. The oracle only reads a settled, sealed run; cancellation,
// timeout and failures still end the proxy scope and seal the fence; a stand that could
// not be ended safely is recovered before the next run is admitted, or that run fails
// as INFRA_ERROR.

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"reproservice/internal/schema"
)

func runOnce(t *testing.T, w *world, o *Orchestrator, id string) (schema.Outcome, string, error) {
	t.Helper()
	w.addRun(id, schema.StateValidating, []string{"f1"})
	return o.executeOnce(context.Background(), id, scenario(10, 60, iv("f1")), []string{"f1"})
}

func indexOf(log []string, entry string) int {
	for i, l := range log {
		if l == entry {
			return i
		}
	}
	return -1
}

func TestEnd_SettleUsesCheckoutWindowAndPrecedesOracle(t *testing.T) {
	w := newWorld()
	var gotTimeout time.Duration
	w.settleFn = func(_ context.Context, _ string, timeout time.Duration) (ProxySettle, error) {
		gotTimeout = timeout
		return ProxySettle{Settled: true}, nil
	}
	o := w.orch()
	if out, _, err := runOnce(t, w, o, "r1"); err != nil || out != schema.OutcomePass {
		t.Fatalf("out=%s err=%v", out, err)
	}
	if gotTimeout != defaultCheckoutTimeout {
		t.Fatalf("settle timeout %v, want the checkout timeout %v", gotTimeout, defaultCheckoutTimeout)
	}
	log := w.logCopy()
	if !(indexOf(log, "settle") < indexOf(log, "deactivate") && indexOf(log, "deactivate") < indexOf(log, "seal") &&
		indexOf(log, "seal") < indexOf(log, "check")) {
		t.Fatalf("the run must settle, end and be sealed before the oracle: %v", log)
	}
}

// Invariant 4/5: a run with unsettled side effects never gets a verdict.
func TestEnd_UnsettledRunIsInfraErrorNeverVerdict(t *testing.T) {
	for name, tc := range map[string]struct {
		settle ProxySettle
		finish ProxyFinish
		want   string
	}{
		"still in flight":    {ProxySettle{Settled: false, Pending: 1}, ProxyFinish{Aborted: 1}, "still in flight"},
		"late request":       {ProxySettle{Settled: true, LateRejected: 1}, ProxyFinish{}, "arrived after"},
		"late at finish":     {ProxySettle{Settled: true}, ProxyFinish{LateRejected: 1}, "arrived after"},
		"ambiguous upstream": {ProxySettle{Settled: true}, ProxyFinish{Ambiguous: 1}, "without a known outcome"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			st := tc.settle
			w.settleFn = func(context.Context, string, time.Duration) (ProxySettle, error) { return st, nil }
			w.finish = tc.finish
			o := w.orch()
			out, _, err := runOnce(t, w, o, "r1")
			if err == nil || out != "" || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("out=%q err=%v, want an infra error containing %q", out, err, tc.want)
			}
			if w.oracleCalls != 0 {
				t.Fatal("the oracle must not judge an unsettled run")
			}
			if w.deactivateCount["r1"] != 1 || w.sealCount["r1"] != 1 {
				t.Fatalf("deactivate=%d seal=%d, want 1/1", w.deactivateCount["r1"], w.sealCount["r1"])
			}
			if o.needsRecovery.Load() {
				t.Fatal("a run that was stopped and sealed leaves the stand safe")
			}
		})
	}
}

func TestEnd_SettleErrorIsInfraError(t *testing.T) {
	w := newWorld()
	w.settleFn = func(context.Context, string, time.Duration) (ProxySettle, error) {
		return ProxySettle{}, errors.New("proxy down")
	}
	if out, _, err := runOnce(t, w, w.orch(), "r1"); err == nil || out != "" || w.oracleCalls != 0 {
		t.Fatalf("out=%q err=%v oracle=%d", out, err, w.oracleCalls)
	}
}

// FR09 + invariant 3: a cancelled run is aborted (no settle wait) and sealed, with a
// context that is NOT the cancelled one.
func TestEnd_CancelAbortsAndSealsWithLiveContext(t *testing.T) {
	w := newWorld()
	ctx, cancel := context.WithCancel(context.Background())
	w.checkout = func(c context.Context, _ string, _ []string) error {
		cancel()
		<-c.Done()
		return c.Err()
	}
	o := w.orch()
	w.addRun("r1", schema.StateValidating, []string{"f1"})
	_, _, err := o.executeOnce(ctx, "r1", scenario(10, 60, iv("f1")), []string{"f1"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want cancellation", err)
	}
	if w.count("settle") != 0 {
		t.Fatal("a cancelled run must be aborted, not settled")
	}
	if w.deactivateCount["r1"] != 1 || w.sealCount["r1"] != 1 || w.admitted != "" {
		t.Fatalf("deactivate=%d seal=%d admitted=%q: a cancelled run must be ended and sealed",
			w.deactivateCount["r1"], w.sealCount["r1"], w.admitted)
	}
	if w.oracleCalls != 0 {
		t.Fatal("no verdict for a cancelled run")
	}
	for _, e := range w.sealCtxErrs {
		if e != nil {
			t.Fatalf("seal ran with a cancelled context (%v): cleanup must not depend on the run's context", e)
		}
	}
}

func TestEnd_CancelDuringSettleAbortsAndIsCancellation(t *testing.T) {
	w := newWorld()
	ctx, cancel := context.WithCancel(context.Background())
	w.settleFn = func(c context.Context, _ string, _ time.Duration) (ProxySettle, error) {
		cancel()
		<-c.Done()
		return ProxySettle{}, c.Err()
	}
	o := w.orch()
	w.addRun("r1", schema.StateValidating, []string{"f1"})
	_, _, err := o.executeOnce(ctx, "r1", scenario(10, 60, iv("f1")), []string{"f1"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want cancellation", err)
	}
	if w.sealCount["r1"] != 1 || w.deactivateCount["r1"] != 1 || w.oracleCalls != 0 {
		t.Fatalf("seal=%d deactivate=%d oracle=%d", w.sealCount["r1"], w.deactivateCount["r1"], w.oracleCalls)
	}
}

// A timed-out checkout may still be running in the SUT: the run is aborted (not
// settled), sealed, and classified TIMEOUT.
func TestEnd_TimeoutAbortsWithoutSettleAndSeals(t *testing.T) {
	w := newWorld()
	w.checkout = func(c context.Context, _ string, _ []string) error {
		<-c.Done()
		return c.Err()
	}
	o := w.orch()
	o.checkoutTimeout = 20 * time.Millisecond
	out, _, err := runOnce(t, w, o, "r1")
	if err != nil || out != schema.OutcomeTimeout {
		t.Fatalf("out=%s err=%v", out, err)
	}
	if w.count("settle") != 0 || w.sealCount["r1"] != 1 {
		t.Fatalf("settle=%d seal=%d, want aborted and sealed", w.count("settle"), w.sealCount["r1"])
	}
	log := w.logCopy()
	if indexOf(log, "seal") > indexOf(log, "check") {
		t.Fatalf("sealed after the oracle: %v", log)
	}
}

func TestEnd_EarlyErrorAfterResetStillSealsWithoutProxy(t *testing.T) {
	w := newWorld()
	w.failState[schema.StateReady] = errors.New("metadata db down")
	_, _, err := runOnce(t, w, w.orch(), "r1")
	if err == nil {
		t.Fatal("expected error")
	}
	if w.sealCount["r1"] != 1 || len(w.deactivateCount) != 0 || w.admitted != "" {
		t.Fatalf("seal=%d deactivate=%v admitted=%q: an admitted run must be sealed even before activation",
			w.sealCount["r1"], w.deactivateCount, w.admitted)
	}
}

// Invariant 10: the first execution of a fresh orchestrator recovers the stand; later
// executions after clean ends do not.
func TestRecovery_OnlyWhenNeeded(t *testing.T) {
	w := newWorld()
	o := w.orch()
	runOnce(t, w, o, "r1")
	runOnce(t, w, o, "r2")
	if n := w.count("abort-active"); n != 1 {
		t.Fatalf("abort-active ran %d times, want once (fresh controller only)", n)
	}
}

// Invariant 10/3: when ending a run fails, the next run is not admitted until the
// stand is recovered -- and if recovery fails, it is not admitted at all.
func TestRecovery_FailedEndBlocksAdmissionUntilRecovered(t *testing.T) {
	for name, breakEnd := range map[string]func(w *world){
		"seal fails":       func(w *world) { w.sealErr = errors.New("lock timeout") },
		"proxy finish err": func(w *world) { w.deactivateErr = errors.New("proxy unreachable") },
		"requests pending": func(w *world) { w.finish = ProxyFinish{Pending: 1} },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			o := w.orch()
			runOnce(t, w, o, "r0") // fresh-start recovery done
			breakEnd(w)
			if _, _, err := runOnce(t, w, o, "r1"); err == nil {
				t.Fatal("a run whose end failed must not get a verdict")
			}
			if !o.needsRecovery.Load() {
				t.Fatal("a failed end must mark the stand for recovery")
			}
			w.sealErr, w.deactivateErr, w.finish = nil, nil, ProxyFinish{}

			// Recovery fails: the next run is not reset, activated or checked out.
			w.abortActiveErr = errors.New("proxy still down")
			resets := w.resetCalls
			out, _, err := runOnce(t, w, o, "r2")
			if err == nil || out != "" || !strings.Contains(err.Error(), "recovery") {
				t.Fatalf("out=%q err=%v, want a recovery infra error", out, err)
			}
			if w.resetCalls != resets || w.activateCount["r2"] != 0 {
				t.Fatal("a run was admitted into an unrecovered stand")
			}

			// Recovery succeeds: abort-active and seal-all precede the reset.
			w.abortActiveErr = nil
			before := len(w.logCopy())
			if out, _, err := runOnce(t, w, o, "r3"); err != nil || out != schema.OutcomePass {
				t.Fatalf("after recovery: out=%s err=%v", out, err)
			}
			tail := w.logCopy()[before:]
			want := []string{"state:RESETTING", "abort-active", "seal-all", "reset"}
			if !reflect.DeepEqual(tail[:4], want) {
				t.Fatalf("recovery order %v, want %v", tail[:4], want)
			}
			if o.needsRecovery.Load() {
				t.Fatal("recovered stand still marked")
			}
		})
	}
}

func TestRecovery_FailedResetMarksStand(t *testing.T) {
	w := newWorld()
	o := w.orch()
	runOnce(t, w, o, "r0")
	w.resetErr = func(int) error { return errors.New("reset verification failed") }
	if _, _, err := runOnce(t, w, o, "r1"); err == nil {
		t.Fatal("expected reset error")
	}
	if !o.needsRecovery.Load() {
		t.Fatal("a failed reset may leave the fence admitting the run; recovery is required")
	}
}

// The stand stays claimed while the run is being ended (settle, finish, seal); it is
// released only after executeOnce returned.
func TestEnd_StandHeldWhileRunEnds(t *testing.T) {
	w := newWorld()
	o := w.orch()
	var busyAtSeal bool // observed while the run is settling
	w.checkout = func(c context.Context, _ string, _ []string) error { return nil }
	run := w.addRun("r1", schema.StateValidating, []string{"f1"})
	if !o.TryAcquire() {
		t.Fatal("acquire")
	}
	w.settleFn = func(context.Context, string, time.Duration) (ProxySettle, error) {
		busyAtSeal = o.busy.Load()
		return ProxySettle{Settled: true}, nil
	}
	o.ExecuteRun(run, scenario(10, 60, iv("f1")))
	if !busyAtSeal {
		t.Fatal("the stand was released before the run ended")
	}
	if o.busy.Load() {
		t.Fatal("stand not released after the run")
	}
}

// Recovery must not admit a run while requests of an earlier run are still in flight,
// nor when the fence cannot be sealed.
func TestRecovery_PendingRequestsOrSealAllFailureBlockAdmission(t *testing.T) {
	for name, set := range map[string]func(w *world){
		"requests still in flight": func(w *world) { w.abortActivePending = 2 },
		"seal-all fails":           func(w *world) { w.sealAllErr = errors.New("lock timeout") },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			set(w)
			o := w.orch() // fresh orchestrator: recovery runs first
			out, _, err := runOnce(t, w, o, "r1")
			if err == nil || out != "" || !strings.Contains(err.Error(), "recovery") {
				t.Fatalf("out=%q err=%v, want a recovery infra error", out, err)
			}
			if w.resetCalls != 0 || w.activateCount["r1"] != 0 {
				t.Fatal("a run was admitted before the stand was recovered")
			}
			if !o.needsRecovery.Load() {
				t.Fatal("a failed recovery must leave the stand marked")
			}
			w.abortActivePending, w.sealAllErr = 0, nil
			if out, _, err := runOnce(t, w, o, "r2"); err != nil || out != schema.OutcomePass {
				t.Fatalf("after the stand became safe: out=%s err=%v", out, err)
			}
		})
	}
}

// The proxy may have applied an activation whose answer was lost: the next run must
// recover the stand (AbortActive) instead of meeting a stale active run forever.
func TestRecovery_FailedActivateMarksStand(t *testing.T) {
	w := newWorld()
	o := w.orch()
	runOnce(t, w, o, "r0")
	w.activateErr = errors.New("proxyclient: activate: context deadline exceeded")
	if _, _, err := runOnce(t, w, o, "r1"); err == nil {
		t.Fatal("expected activation error")
	}
	if !o.needsRecovery.Load() || w.sealCount["r1"] != 1 {
		t.Fatalf("needsRecovery=%v seal=%d: a failed activation must seal and mark the stand", o.needsRecovery.Load(), w.sealCount["r1"])
	}
	w.activateErr = nil
	before := w.count("abort-active")
	if out, _, err := runOnce(t, w, o, "r2"); err != nil || out != schema.OutcomePass || w.count("abort-active") != before+1 {
		t.Fatalf("next run: out=%s err=%v; it must recover first", out, err)
	}
}
