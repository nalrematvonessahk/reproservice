package proxy

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"reproservice/internal/schema"
)

// activeRun holds the single run currently allowed to have faults applied, matching
// the architecture's "занятый стенд" (busy stand) model: one run at a time.
//
// Run lifecycle (DEMO-74). A run's requests are admitted only while its scope is open.
// Every admitted request is counted in flight until its handler returns, and runs under
// the scope's context, not the caller's: a caller that gives up (e.g. orders' client
// timeout) does not cancel the request -- on a real network a slow request still reaches
// its server, which is what the delay/retry scenarios reproduce -- but ending the run
// does. The controller ends a run in two steps:
//
//   - settle: admission closes (a later request of the run is rejected with 503 and
//     counted as late), and the proxy waits, bounded, until no request of the run is in
//     flight, so every side effect of the run has landed before the oracle reads it.
//   - finish/abort: the scope's context is cancelled -- a request that has not been
//     sent upstream yet (in a delay, in an FR13 hold, about to be forwarded) is answered
//     503 and never sent; an upstream call already in progress is allowed to complete
//     (bounded by the upstream timeout), because cutting it off would not stop the
//     service from processing what it already received and would only make the outcome
//     unknown -- the run id joins a bounded list of terminated runs whose requests are
//     rejected, and the proxy waits, bounded, for the run's handlers to return. When
//     finish reports nothing pending, no request of the run is still on its way to, or
//     being processed by, an upstream service.
//
// Requests of no run, or of a run the proxy has never seen, pass through unfaulted as
// before (health checks, the overhead measurement tool); the test-app database's run
// fence rejects any write they make for a run that is not admitted.
type activeRun struct {
	mu  sync.Mutex
	cur *runScope // nil when no run is active

	// changed is closed (and replaced) whenever anything a waiter may be waiting for
	// changes: an intervention executed, a request left, a run ended.
	changed chan struct{}

	inflightAll int // admitted run requests in flight, across current and ended scopes

	terminated     map[string]bool
	terminatedRing []string
	terminatedNext int
}

// runScope is one activated run.
type runScope struct {
	id            string
	ctx           context.Context
	cancel        context.CancelFunc
	interventions map[string]schema.Intervention // keyed by Selector.Key()
	fired         map[string]int                 // intervention ID -> selector matches this run (FR03)

	// FR13 ordering state: which interventions are active, which have executed, and how
	// many matched requests were released without their fault because a predecessor
	// never executed.
	active   map[string]bool
	executed map[string]bool
	blocked  map[string]int

	admitting    bool
	inflight     int
	lateRejected int // requests of the run that arrived after admission closed
	aborted      int // admitted requests ended by the run's end before reaching upstream
	ambiguous    int // upstream calls cut off by the upstream timeout: outcome unknown
}

// Errors of activate, mapped to control-plane reasons in control.go.
var (
	errStandBusy = errors.New("stand busy with another run")
	errRunEnded  = errors.New("run has already ended")
)

// terminatedCap bounds the remembered ended runs; older ids fall back to pass-through,
// where the database fence still rejects their writes.
const terminatedCap = 256

// lifecycleReport is what settle and finish report about a run's requests.
type lifecycleReport struct {
	Settled      bool `json:"settled"`
	Pending      int  `json:"pending"`
	LateRejected int  `json:"late_rejected"`
	Aborted      int  `json:"aborted"`
	Ambiguous    int  `json:"ambiguous"`
}

func (a *activeRun) broadcastLocked() {
	if a.changed != nil {
		close(a.changed)
	}
	a.changed = make(chan struct{})
}

func (a *activeRun) waitChanLocked() <-chan struct{} {
	if a.changed == nil {
		a.changed = make(chan struct{})
	}
	return a.changed
}

// activeID is the active run's id, "" when none.
func (a *activeRun) activeID() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur == nil {
		return ""
	}
	return a.cur.id
}

func (a *activeRun) isTerminatedLocked(runID string) bool { return a.terminated[runID] }

func (a *activeRun) rememberTerminatedLocked(runID string) {
	if a.terminated == nil {
		a.terminated = make(map[string]bool, terminatedCap)
		a.terminatedRing = make([]string, terminatedCap)
	}
	if a.terminated[runID] {
		return
	}
	if old := a.terminatedRing[a.terminatedNext]; old != "" {
		delete(a.terminated, old)
	}
	a.terminatedRing[a.terminatedNext] = runID
	a.terminatedNext = (a.terminatedNext + 1) % terminatedCap
	a.terminated[runID] = true
}

func (a *activeRun) activate(runID string, ivs []schema.Intervention) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur != nil && a.cur.id != runID {
		return fmt.Errorf("%w: run %s is active", errStandBusy, a.cur.id)
	}
	if a.isTerminatedLocked(runID) {
		return fmt.Errorf("%w: run %s cannot be activated again", errRunEnded, runID)
	}
	sc := a.cur
	if sc == nil {
		ctx, cancel := context.WithCancel(context.Background())
		sc = &runScope{id: runID, ctx: ctx, cancel: cancel, admitting: true}
	}
	// Re-activating the active run replaces its interventions and counts but keeps
	// its context, admission state and in-flight tracking, so a later settle or finish
	// still waits for every request of the run.
	sc.interventions = make(map[string]schema.Intervention, len(ivs))
	sc.fired = make(map[string]int, len(ivs))
	sc.active = make(map[string]bool, len(ivs))
	sc.executed = map[string]bool{}
	sc.blocked = map[string]int{}
	for _, iv := range ivs {
		sc.interventions[iv.Selector.Key()] = iv
		sc.fired[iv.ID] = 0
		sc.active[iv.ID] = true
	}
	a.cur = sc
	a.broadcastLocked()
	return nil
}

func (a *activeRun) deactivate(runID string) error {
	_, _, err := a.finish(runID)
	return err
}

// finish ends the run's fault scope (aborting what is still in flight, see terminate)
// and returns how many times each activated intervention's selector matched (0 = the
// event never occurred, >1 = ambiguous) and how many of those matches were released
// without the fault because a predecessor did not execute first (FR13); the controller
// turns any of these into INAPPLICABLE.
func (a *activeRun) finish(runID string) (map[string]int, map[string]int, error) {
	fired, blocked, _, err := a.terminate(runID, defaultFinishWait)
	return fired, blocked, err
}

// defaultFinishWait bounds how long finish waits for the ended run's handlers to return
// once their context is cancelled; they only have to notice the cancellation and, at
// worst, finish one event POST to the controller (2 s client timeout).
const defaultFinishWait = 5 * time.Second

// terminate ends runID: admission closes, the scope's context is cancelled (no delayed,
// held or not-yet-forwarded request of the run reaches upstream any more), the run id is
// remembered as terminated, and terminate waits up to wait for the run's handlers to
// return. Pending > 0 in the report means some did not return in time.
func (a *activeRun) terminate(runID string, wait time.Duration) (map[string]int, map[string]int, lifecycleReport, error) {
	a.mu.Lock()
	if a.cur == nil || a.cur.id != runID {
		a.mu.Unlock()
		return nil, nil, lifecycleReport{}, fmt.Errorf("run %s is not the active run", runID)
	}
	sc := a.cur
	sc.admitting = false
	sc.cancel()
	fired, blocked := sc.fired, sc.blocked
	a.cur = nil
	a.rememberTerminatedLocked(runID)
	a.broadcastLocked()
	a.mu.Unlock()

	rep := a.waitIdle(sc, wait)
	return fired, blocked, rep, nil
}

// settle closes admission for runID and waits up to timeout until none of its requests
// is in flight. It never cancels anything: requests still in flight when it gives up
// keep running until finish/abort ends the run.
func (a *activeRun) settle(runID string, timeout time.Duration) (lifecycleReport, error) {
	return a.settleCtx(context.Background(), runID, timeout)
}

// settleCtx is settle that also stops waiting when ctx ends (the controller gave up).
func (a *activeRun) settleCtx(ctx context.Context, runID string, timeout time.Duration) (lifecycleReport, error) {
	a.mu.Lock()
	if a.cur == nil || a.cur.id != runID {
		a.mu.Unlock()
		return lifecycleReport{}, fmt.Errorf("run %s is not the active run", runID)
	}
	sc := a.cur
	sc.admitting = false
	a.mu.Unlock()
	return a.waitIdleCtx(ctx, sc, timeout), nil
}

// waitIdle waits until sc has no request in flight or wait elapses.
func (a *activeRun) waitIdle(sc *runScope, wait time.Duration) lifecycleReport {
	return a.waitIdleCtx(context.Background(), sc, wait)
}

func (a *activeRun) waitIdleCtx(ctx context.Context, sc *runScope, wait time.Duration) lifecycleReport {
	deadline := time.Now().Add(wait)
	for {
		a.mu.Lock()
		rep := lifecycleReport{Settled: sc.inflight == 0, Pending: sc.inflight, LateRejected: sc.lateRejected,
			Aborted: sc.aborted, Ambiguous: sc.ambiguous}
		ch := a.waitChanLocked()
		a.mu.Unlock()
		remaining := time.Until(deadline)
		if rep.Settled || remaining <= 0 || ctx.Err() != nil {
			return rep
		}
		timer := time.NewTimer(remaining)
		select {
		case <-ch:
		case <-timer.C:
		case <-ctx.Done():
		}
		timer.Stop()
	}
}

// abortActive ends whichever run is active (recovery after a controller restart or an
// interrupted cleanup) and waits up to wait until no admitted run request is in flight,
// including requests of runs that ended earlier. It returns the run it ended ("" if
// none) and how many requests were still in flight when it gave up.
func (a *activeRun) abortActive(wait time.Duration) (string, int) {
	a.mu.Lock()
	ended := ""
	if a.cur != nil {
		ended = a.cur.id
		a.cur.admitting = false
		a.cur.cancel()
		a.rememberTerminatedLocked(ended)
		a.cur = nil
		a.broadcastLocked()
	}
	a.mu.Unlock()

	deadline := time.Now().Add(wait)
	for {
		a.mu.Lock()
		n := a.inflightAll
		ch := a.waitChanLocked()
		a.mu.Unlock()
		remaining := time.Until(deadline)
		if n == 0 || remaining <= 0 {
			return ended, n
		}
		timer := time.NewTimer(remaining)
		select {
		case <-ch:
		case <-timer.C:
		}
		timer.Stop()
	}
}

type admitKind int

const (
	admitPassThrough admitKind = iota // not a request of an active or ended run
	admitRun                          // admitted into the active run's scope
	admitRejected                     // a request of a run that is settling or has ended
)

type admission struct {
	kind    admitKind
	scope   *runScope
	iv      schema.Intervention
	matched bool
	reason  string
}

// admit decides, atomically with settle/finish, what happens to one request of runID.
// An admitted request must be released with release(scope) when its handler returns.
func (a *activeRun) admit(runID string, sel schema.Selector) admission {
	a.mu.Lock()
	defer a.mu.Unlock()
	if runID != "" && a.cur != nil && a.cur.id == runID {
		sc := a.cur
		if !sc.admitting {
			sc.lateRejected++
			return admission{kind: admitRejected, reason: fmt.Sprintf("run %s is settling: no new requests are admitted", runID)}
		}
		sc.inflight++
		a.inflightAll++
		iv, ok := a.lookupLocked(sc, sel)
		return admission{kind: admitRun, scope: sc, iv: iv, matched: ok}
	}
	if runID != "" && a.isTerminatedLocked(runID) {
		return admission{kind: admitRejected, reason: fmt.Sprintf("run %s has ended", runID)}
	}
	return admission{kind: admitPassThrough}
}

func (a *activeRun) release(sc *runScope) {
	a.mu.Lock()
	defer a.mu.Unlock()
	sc.inflight--
	a.inflightAll--
	a.broadcastLocked()
}

func (a *activeRun) noteAborted(sc *runScope) {
	a.mu.Lock()
	sc.aborted++
	a.mu.Unlock()
}

func (a *activeRun) noteAmbiguous(sc *runScope) {
	a.mu.Lock()
	sc.ambiguous++
	a.mu.Unlock()
}

type holdResult int

const (
	holdReady   holdResult = iota // every predecessor executed: apply the fault
	holdBlocked                   // a predecessor cannot or did not execute in time: release unfaulted (FR13)
	holdAborted                   // the run ended while waiting: do not forward at all
)

// awaitPredecessors implements FR13 "release only after the predecessor": it holds
// the caller until every intervention iv depends on has executed in this run. It
// returns holdBlocked -- and counts iv as blocked -- if a predecessor is not active in
// this run (it can never execute) or does not execute within hold, and holdAborted
// without counting if the run ends while waiting: a request of an ended run is never
// forwarded.
func (a *activeRun) awaitPredecessors(sc *runScope, iv schema.Intervention, hold time.Duration) holdResult {
	deadline := time.Now().Add(hold)
	for {
		a.mu.Lock()
		if a.cur != sc || sc.ctx.Err() != nil {
			a.mu.Unlock()
			return holdAborted
		}
		ready, possible := true, true
		for _, dep := range iv.DependsOn {
			if !sc.active[dep] {
				possible = false
			}
			if !sc.executed[dep] {
				ready = false
			}
		}
		if ready {
			a.mu.Unlock()
			return holdReady
		}
		remaining := time.Until(deadline)
		if !possible || remaining <= 0 {
			sc.blocked[iv.ID]++
			a.mu.Unlock()
			return holdBlocked
		}
		changed := a.waitChanLocked()
		a.mu.Unlock()

		timer := time.NewTimer(remaining)
		select {
		case <-changed:
		case <-sc.ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
	}
}

// markExecuted records that iv's fault has been carried out in this run and wakes
// requests waiting on it (FR13).
func (a *activeRun) markExecuted(sc *runScope, id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur != sc || sc.executed[id] {
		return
	}
	sc.executed[id] = true
	a.broadcastLocked()
}

// lookup matches sel against runID's interventions and counts the match (FR03).
func (a *activeRun) lookup(runID string, sel schema.Selector) (schema.Intervention, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur == nil || a.cur.id != runID {
		return schema.Intervention{}, false
	}
	return a.lookupLocked(a.cur, sel)
}

func (a *activeRun) lookupLocked(sc *runScope, sel schema.Selector) (schema.Intervention, bool) {
	iv, ok := sc.interventions[sel.Key()]
	if ok {
		sc.fired[iv.ID]++
	}
	return iv, ok
}
