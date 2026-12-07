// proxy sits between the demo SUT services and implements the HTTP-level fault
// injection described in docs/07-architecture.md and ADR-001: it completes the
// request to upstream, logs the event, THEN applies the fault action downstream --
// this ordering is what makes "lose a successful response" (FR05) possible.
//
// Routing convention: a request path /{target}/{rest...} is forwarded to the
// upstream base URL registered for {target} (see -routes flag / ROUTES env var).
// The caller must set X-Logical-Operation, X-Source and X-Attempt headers; these,
// plus the path and method, form the Selector key used to match active interventions
// (ADR-002). X-Run-Id scopes matching to the currently active run; traffic for any
// other run (or no run) passes through unfaulted.
//
// Admin API (loopback-only by convention; see NFR01 for the controller, which is the
// only piece required to bind 127.0.0.1 -- the proxy's admin port is configured the
// same way in deploy/docker-compose.yml): the controller calls POST /admin/run to
// activate a run's intervention set before RUNNING, and DELETE /admin/run to clear it.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"reproservice/internal/httpx"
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
		return fmt.Errorf("stand busy with run %s", a.cur.id)
	}
	if a.isTerminatedLocked(runID) {
		return fmt.Errorf("run %s has already ended and cannot be activated again", runID)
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

type eventSink struct {
	controllerURL string
	client        *http.Client
}

func (s *eventSink) emit(ev schema.Event) {
	if s.controllerURL == "" {
		return
	}
	b, _ := json.Marshal(ev)
	url := strings.TrimRight(s.controllerURL, "/") + "/internal/runs/" + ev.RunID + "/events"
	resp, err := s.client.Post(url, "application/json", strings.NewReader(string(b)))
	if err != nil {
		log.Printf("proxy: emit event: %v", err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		log.Printf("proxy: emit event %s for run %q: controller answered %d", ev.EventID, ev.RunID, resp.StatusCode)
	}
}

type server struct {
	routes    map[string]*url.URL
	run       *activeRun
	sink      *eventSink
	startedAt time.Time
	// holdTimeout bounds how long a request waits for its predecessor (FR13). It must
	// stay well under the checkout timeout so a held request cannot cause a TIMEOUT.
	holdTimeout time.Duration
	// upstreamTimeout bounds one call to an upstream service. Zero means
	// defaultUpstreamTimeout.
	upstreamTimeout time.Duration
}

// defaultUpstreamTimeout bounds one upstream call. The demo services answer with one
// single-row write, so a call that takes this long is stuck; it stays below the
// controller's settle window (the 15 s checkout timeout) so a stuck call ends -- and is
// reported as ambiguous -- before the controller gives up on settling the run.
const defaultUpstreamTimeout = 10 * time.Second

// maxRunRequestBody caps the body the proxy buffers for a run request; the demo
// services exchange small JSON documents.
const maxRunRequestBody = 1 << 20

func (s *server) upstreamBound() time.Duration {
	if s.upstreamTimeout > 0 {
		return s.upstreamTimeout
	}
	return defaultUpstreamTimeout
}

func (s *server) handleProxy(w http.ResponseWriter, r *http.Request) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	if len(parts) < 1 || parts[0] == "" {
		httpx.WriteError(w, 400, "BAD_ROUTE", "path must start with /{target}/...", "")
		return
	}
	target := parts[0]
	rest := "/"
	if len(parts) == 2 {
		rest = "/" + parts[1]
	}
	upstream, ok := s.routes[target]
	if !ok {
		httpx.WriteError(w, 404, "UNKNOWN_TARGET", fmt.Sprintf("no upstream registered for %q", target), "target")
		return
	}

	// NFR02: headers are forwarded to upstream untouched (masking them here broke the
	// services' own auth). Secrets stay out of the journal by construction:
	// schema.Event has no header fields, and the proxy never logs request headers.
	logicalOp := r.Header.Get("X-Logical-Operation")
	source := r.Header.Get("X-Source")
	runID := r.Header.Get("X-Run-Id")
	attempt, _ := strconv.Atoi(r.Header.Get("X-Attempt"))
	if attempt == 0 {
		attempt = 1
	}

	sel := schema.Selector{
		LogicalOperation: logicalOp,
		Source:           source,
		Target:           target,
		Method:           r.Method,
		NormalizedPath:   rest,
		Attempt:          attempt,
	}
	event := func(eventID string, offset int64, actionID string, phase schema.EventPhase, result schema.EventResult, status int) schema.Event {
		return schema.Event{
			EventID: eventID, RunID: runID, LogicalOperation: logicalOp, Source: source,
			Target: target, Method: r.Method, NormalizedPath: rest, Attempt: attempt,
			MonotonicOffsetMs: offset, ActionID: actionID, Phase: phase, Result: result,
			StatusCode: status, CreatedAt: time.Now(),
		}
	}

	adm := s.run.admit(runID, sel)
	switch adm.kind {
	case admitRejected:
		// Never forwarded: a request of a run that is settling or has ended must not
		// reach upstream (DEMO-74).
		log.Printf("proxy: rejected %s %s%s of run %s: %s", r.Method, target, rest, runID, adm.reason)
		httpx.WriteError(w, 503, "RUN_NOT_ADMITTING", adm.reason, "")
		return
	case admitPassThrough:
		ctx, cancel := context.WithTimeout(r.Context(), s.upstreamBound())
		defer cancel()
		offset := time.Since(s.startedAt).Milliseconds()
		status, _ := s.forward(w, r.WithContext(ctx), upstream, rest)
		s.sink.emit(event(newID(), offset, "", schema.PhaseResponse, schema.ResultForwarded, status))
		return
	}

	sc := adm.scope
	defer s.run.release(sc)
	iv, matched := adm.iv, adm.matched

	// The request now belongs to the run, not to the caller: buffer the (small) body
	// and run under the scope's context, so the caller giving up does not cancel it but
	// the run ending does.
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRunRequestBody+1))
	if err != nil || len(body) > maxRunRequestBody {
		// The request already counts as a selector match: its fault was not applied,
		// so the run must not be judged as if it had been.
		s.run.noteAmbiguous(sc)
		httpx.WriteError(w, 400, "INVALID_BODY", "request body unreadable or larger than 1 MiB", "")
		return
	}
	r = r.WithContext(sc.ctx)
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	abort := func(stage string) {
		s.run.noteAborted(sc)
		log.Printf("proxy: run %s ended during %s; %s %s%s not forwarded", runID, stage, r.Method, target, rest)
		httpx.WriteError(w, 503, "RUN_ENDED", fmt.Sprintf("run %s ended before the request was forwarded", runID), "")
	}

	// FR13: a request whose intervention depends on others is held until they have
	// executed. If that does not happen, the request is released without the fault
	// and the journal says so; the run reports it as blocked. If the run ends while
	// the request is held, it is not forwarded at all.
	if matched && len(iv.DependsOn) > 0 {
		switch s.run.awaitPredecessors(sc, iv, s.holdTimeout) {
		case holdAborted:
			abort("an FR13 hold")
			return
		case holdBlocked:
			offset := time.Since(s.startedAt).Milliseconds()
			status, sent := s.forwardRun(w, r, sc, upstream, rest)
			if !sent {
				abort("an FR13 hold")
				return
			}
			s.sink.emit(event(newID(), offset, iv.ID, schema.PhaseResponse, schema.ResultHeld, status))
			return
		}
	}
	if matched {
		defer s.run.markExecuted(sc, iv.ID)
	}

	offset := time.Since(s.startedAt).Milliseconds()
	eventID := newID()

	if matched && iv.Action.Type == schema.ActionHTTPError {
		// FR04: the error is synthesized before the request ever reaches upstream.
		s.sink.emit(event(eventID, offset, iv.ID, schema.PhaseFault, schema.ResultFaulted, iv.Action.StatusCode))
		httpx.WriteError(w, iv.Action.StatusCode, "INJECTED_FAULT", "synthesized upstream error", "")
		return
	}

	// FR04: a delayed request is forwarded after the delay, and its event carries the
	// intervention id with result "faulted" so the journal shows the injected delay.
	// The delay ends early, without forwarding, if the run ends first.
	actionID, result := "", schema.ResultForwarded
	if matched && iv.Action.Type == schema.ActionDelay {
		timer := time.NewTimer(time.Duration(iv.Action.DelayMs) * time.Millisecond)
		select {
		case <-timer.C:
		case <-sc.ctx.Done():
			timer.Stop()
			abort("an injected delay")
			return
		}
		actionID, result = iv.ID, schema.ResultFaulted
	}

	if matched && iv.Action.Type == schema.ActionDropResponseAfterSuccess {
		s.proxyAndMaybeDrop(w, r, sc, upstream, rest, eventID, runID, logicalOp, source, target, attempt, offset, iv.ID)
		return
	}

	// Plain forward (including the delay case, after the delay above).
	status, sent := s.forwardRun(w, r, sc, upstream, rest)
	if !sent {
		abort("forwarding")
		return
	}
	s.sink.emit(event(eventID, offset, actionID, schema.PhaseResponse, result, status))
}

// upstreamCtx is the context of one upstream call of a run: it is NOT cancelled when
// the run ends (a call in progress completes, see activeRun), only bounded.
func (s *server) upstreamCtx(sc *runScope) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(sc.ctx), s.upstreamBound())
}

// forwardRun forwards a run request unless the run has already ended (sent=false: the
// caller answers 503). A call cut off by the upstream timeout is counted as ambiguous:
// it may or may not have reached the service's database.
func (s *server) forwardRun(w http.ResponseWriter, r *http.Request, sc *runScope, upstream *url.URL, rest string) (status int, sent bool) {
	if sc.ctx.Err() != nil {
		return 0, false
	}
	ctx, cancel := s.upstreamCtx(sc)
	defer cancel()
	status, cutOff := s.forward(w, r.WithContext(ctx), upstream, rest)
	if cutOff {
		s.run.noteAmbiguous(sc)
	}
	return status, true
}

// proxyAndMaybeDrop implements ADR-001 literally: it completes the call to upstream
// itself (not via the streaming reverse proxy, so it can inspect the status code),
// logs the successful completion, and only then decides whether to relay the response
// to the caller or hijack the connection and close it without writing anything.
func (s *server) proxyAndMaybeDrop(w http.ResponseWriter, r *http.Request, sc *runScope, upstream *url.URL, rest, eventID, runID, logicalOp, source, target string, attempt int, offset int64, actionID string) {
	body, _ := io.ReadAll(r.Body)
	if sc.ctx.Err() != nil {
		s.run.noteAborted(sc)
		httpx.WriteError(w, 503, "RUN_ENDED", fmt.Sprintf("run %s ended before the request was forwarded", runID), "")
		return
	}
	ctx, cancel := s.upstreamCtx(sc)
	defer cancel()
	outReq, err := http.NewRequestWithContext(ctx, r.Method, upstream.String()+rest, bytes.NewReader(body))
	if err != nil {
		httpx.WriteError(w, 502, "BAD_UPSTREAM_REQUEST", err.Error(), "")
		return
	}
	outReq.Header = r.Header.Clone()

	resp, err := http.DefaultClient.Do(outReq)
	if err != nil {
		if ctx.Err() != nil {
			s.run.noteAmbiguous(sc)
		}
		httpx.WriteError(w, 502, "UPSTREAM_UNAVAILABLE", err.Error(), "")
		return
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil && ctx.Err() != nil {
		s.run.noteAmbiguous(sc)
	}

	s.sink.emit(schema.Event{
		EventID: eventID, RunID: runID, LogicalOperation: logicalOp, Source: source,
		Target: target, Method: r.Method, NormalizedPath: rest, Attempt: attempt,
		MonotonicOffsetMs: offset, Phase: schema.PhaseResponse, Result: schema.ResultForwarded,
		StatusCode: resp.StatusCode, CreatedAt: time.Now(),
	})

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Action only fires "after success" (FR05); forward failures through untouched.
		w.WriteHeader(resp.StatusCode)
		w.Write(respBody)
		return
	}

	dropEventID := newID()
	s.sink.emit(schema.Event{
		EventID: dropEventID, RunID: runID, LogicalOperation: logicalOp, Source: source,
		Target: target, Method: r.Method, NormalizedPath: rest, Attempt: attempt,
		ParentEventID: eventID, MonotonicOffsetMs: time.Since(s.startedAt).Milliseconds(),
		ActionID: actionID, Phase: schema.PhaseFault, Result: schema.ResultDropped,
		StatusCode: resp.StatusCode, CreatedAt: time.Now(),
	})

	hj, ok := w.(http.Hijacker)
	if !ok {
		// Fallback for response writers that can't be hijacked: closest approximation
		// is an abrupt non-2xx with no body, which still breaks the caller's happy path.
		w.WriteHeader(599)
		return
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		w.WriteHeader(599)
		return
	}
	conn.Close() // the operation succeeded upstream, but the caller never finds out
}

// forward relays r to upstream under r's context and reports the status written to
// the caller and whether the call was cut off by that context (cancelled or timed out).
func (s *server) forward(w http.ResponseWriter, r *http.Request, upstream *url.URL, rest string) (int, bool) {
	rec := &statusRecorder{ResponseWriter: w, status: 200}
	cutOff := false
	rp := httputil.NewSingleHostReverseProxy(upstream)
	rp.ErrorHandler = func(rw http.ResponseWriter, req *http.Request, err error) {
		cutOff = errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
		httpx.WriteError(rw, 502, "UPSTREAM_UNAVAILABLE", err.Error(), "")
		rec.status = 502
	}
	r.URL.Path = singleJoiningSlash(upstream.Path, rest)
	rp.ServeHTTP(rec, r)
	return rec.status, cutOff
}

func singleJoiningSlash(a, b string) string {
	aslash := strings.HasSuffix(a, "/")
	bslash := strings.HasPrefix(b, "/")
	switch {
	case aslash && bslash:
		return a + b[1:]
	case !aslash && !bslash:
		return a + "/" + b
	}
	return a + b
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

type activateRequest struct {
	Interventions []schema.Intervention `json:"interventions"`
}

func (s *server) handleAdminActivate(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("run_id")
	var req activateRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, 400, "INVALID_BODY", err.Error(), "")
		return
	}
	if err := s.run.activate(runID, req.Interventions); err != nil {
		httpx.WriteError(w, 409, "STAND_BUSY", err.Error(), "")
		return
	}
	httpx.WriteJSON(w, 200, map[string]string{"status": "activated"})
}

// maxAdminWait caps the waits a caller may request from the admin API.
const maxAdminWait = 60 * time.Second

func waitParam(raw string, def time.Duration) (time.Duration, error) {
	if raw == "" {
		return def, nil
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms < 0 || time.Duration(ms)*time.Millisecond > maxAdminWait {
		return 0, fmt.Errorf("wait must be an integer number of milliseconds in [0, %d]", maxAdminWait.Milliseconds())
	}
	return time.Duration(ms) * time.Millisecond, nil
}

// handleAdminSettle closes admission for the run and waits (?timeout_ms, bounded) until
// none of its requests is in flight.
func (s *server) handleAdminSettle(w http.ResponseWriter, r *http.Request) {
	timeout, err := waitParam(r.URL.Query().Get("timeout_ms"), 0)
	if err != nil {
		httpx.WriteError(w, 400, "INVALID_TIMEOUT", err.Error(), "timeout_ms")
		return
	}
	rep, err := s.run.settleCtx(r.Context(), r.PathValue("run_id"), timeout)
	if err != nil {
		httpx.WriteError(w, 409, "NOT_ACTIVE_RUN", err.Error(), "")
		return
	}
	httpx.WriteJSON(w, 200, rep)
}

// handleAdminDeactivate ends the run (see activeRun.terminate) and reports the match
// counts plus what happened to its in-flight requests (?wait_ms bounds the wait).
func (s *server) handleAdminDeactivate(w http.ResponseWriter, r *http.Request) {
	wait, err := waitParam(r.URL.Query().Get("wait_ms"), defaultFinishWait)
	if err != nil {
		httpx.WriteError(w, 400, "INVALID_WAIT", err.Error(), "wait_ms")
		return
	}
	fired, blocked, rep, err := s.run.terminate(r.PathValue("run_id"), wait)
	if err != nil {
		httpx.WriteError(w, 409, "NOT_ACTIVE_RUN", err.Error(), "")
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"status": "deactivated", "fired": fired, "blocked": blocked,
		"settled": rep.Settled, "pending": rep.Pending, "late_rejected": rep.LateRejected,
		"aborted": rep.Aborted, "ambiguous": rep.Ambiguous})
}

// handleAdminAbortActive ends whatever run is active and waits (?wait_ms, bounded)
// until no run request is in flight; the controller uses it to recover the stand.
func (s *server) handleAdminAbortActive(w http.ResponseWriter, r *http.Request) {
	wait, err := waitParam(r.URL.Query().Get("wait_ms"), defaultFinishWait)
	if err != nil {
		httpx.WriteError(w, 400, "INVALID_WAIT", err.Error(), "wait_ms")
		return
	}
	ended, pending := s.run.abortActive(wait)
	httpx.WriteJSON(w, 200, map[string]any{"aborted_run": ended, "pending": pending})
}

func main() {
	routesEnv := envDefault("ROUTES", "payments=http://localhost:8082,inventory=http://localhost:8083")
	routes, err := parseRoutes(routesEnv)
	if err != nil {
		log.Fatalf("proxy: %v", err)
	}
	holdMs, err := strconv.Atoi(envDefault("DEPENDENCY_HOLD_MS", "2000"))
	if err != nil || holdMs < 0 {
		log.Fatalf("proxy: DEPENDENCY_HOLD_MS must be a non-negative integer")
	}
	upstreamMs, err := strconv.Atoi(envDefault("UPSTREAM_TIMEOUT_MS", strconv.Itoa(int(defaultUpstreamTimeout.Milliseconds()))))
	if err != nil || upstreamMs <= 0 {
		log.Fatalf("proxy: UPSTREAM_TIMEOUT_MS must be a positive integer")
	}
	s := &server{
		routes:          routes,
		run:             &activeRun{},
		sink:            &eventSink{controllerURL: os.Getenv("CONTROLLER_INTERNAL_URL"), client: &http.Client{Timeout: 2 * time.Second}},
		startedAt:       time.Now(),
		holdTimeout:     time.Duration(holdMs) * time.Millisecond,
		upstreamTimeout: time.Duration(upstreamMs) * time.Millisecond,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /admin/runs/{run_id}/activate", s.handleAdminActivate)
	mux.HandleFunc("POST /admin/runs/{run_id}/settle", s.handleAdminSettle)
	mux.HandleFunc("DELETE /admin/runs/{run_id}/activate", s.handleAdminDeactivate)
	mux.HandleFunc("POST /admin/abort-active", s.handleAdminAbortActive)
	mux.HandleFunc("/", s.handleProxy)

	addr := envDefault("LISTEN_ADDR", ":9000")
	log.Printf("proxy listening on %s, routes=%v", addr, routesKeys(routes))
	srv := &http.Server{
		Addr:    addr,
		Handler: mux,
		// Bound how long a caller can hold a request slot while sending it: a run
		// request counts as in flight from admission, and a client that never finishes
		// its body would otherwise keep recovery waiting forever. No write timeout: a
		// legitimate delay fault holds the response for delay_ms.
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}

func parseRoutes(spec string) (map[string]*url.URL, error) {
	out := map[string]*url.URL{}
	for _, pair := range strings.Split(spec, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		kv := strings.SplitN(pair, "=", 2)
		if len(kv) != 2 {
			return nil, fmt.Errorf("invalid route entry %q", pair)
		}
		u, err := url.Parse(kv[1])
		if err != nil {
			return nil, fmt.Errorf("invalid route url %q: %w", kv[1], err)
		}
		out[kv[0]] = u
	}
	return out, nil
}

func routesKeys(m map[string]*url.URL) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func envDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

var idCounter struct {
	sync.Mutex
	n int64
}

// newID produces a locally-unique, time-ordered event id. It is intentionally not a
// random trace id -- ADR-002 requires the replay key to be the Selector, not an id.
func newID() string {
	idCounter.Lock()
	idCounter.n++
	n := idCounter.n
	idCounter.Unlock()
	return fmt.Sprintf("ev-%d-%d", time.Now().UnixNano(), n)
}
