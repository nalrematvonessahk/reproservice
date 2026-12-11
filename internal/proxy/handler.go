package proxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"reproservice/internal/httpx"
	"reproservice/internal/schema"
)

// server is the proxy's data plane: it forwards /{target}/... to the registered
// upstream and applies the active run's interventions (ADR-001: the fault comes after
// the upstream call where the action requires it).
type server struct {
	routes    map[string]*url.URL
	run       *activeRun
	sink      EventSink
	log       *slog.Logger
	startedAt time.Time
	// holdTimeout bounds how long a request waits for its predecessor (FR13). It must
	// stay well under the checkout timeout so a held request cannot cause a TIMEOUT.
	holdTimeout time.Duration
	// upstreamTimeout bounds one call to an upstream service. Zero means
	// defaultUpstreamTimeout.
	upstreamTimeout time.Duration

	// grpcRoutes are the gRPC targets (FR15, grpc.go), each served on its own listener.
	grpcRoutes map[string]*url.URL
	grpcOnce   sync.Once
	grpcHTTP   *http.Client

	// metrics is nil in tests that do not need it (metrics.go).
	metrics *proxyMetrics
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
	if _, ok := s.routes[target]; !ok {
		httpx.WriteError(w, 404, "UNKNOWN_TARGET", fmt.Sprintf("no upstream registered for %q", target), "target")
		return
	}
	s.serve(w, r, target, rest, false)
}

// fail answers a request the proxy itself refuses or cannot complete: a JSON error for
// an HTTP caller, a gRPC status for a gRPC caller (FR15).
func (s *server) fail(w http.ResponseWriter, isGRPC bool, status int, code, msg string) {
	s.metrics.refuse(code)
	if isGRPC {
		writeGRPCStatus(w, grpcCodeForHTTP(status), code+": "+msg)
		return
	}
	httpx.WriteError(w, status, code, msg, "")
}

// serve applies the active run to one request for target. isGRPC selects the gRPC
// route behaviour (grpc.go); the run logic -- admission, FR13 holds, delays, the
// journal -- is the same for both protocols.
func (s *server) serve(w http.ResponseWriter, r *http.Request, target, rest string, isGRPC bool) {
	defer s.metrics.observe(target, isGRPC, time.Now())
	upstream := s.routes[target]
	if isGRPC {
		upstream = s.grpcRoutes[target]
	}

	// NFR02: headers are forwarded to upstream untouched (masking them here broke the
	// services' own auth). Secrets stay out of the journal by construction:
	// schema.Event has no header fields, and the proxy never logs request headers.
	// gRPC metadata arrives as the same (lower-case) HTTP/2 headers.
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
	event := func(eventID string, offset int64, actionID string, phase schema.EventPhase, result schema.EventResult, status int, grpcCode *int) schema.Event {
		return schema.Event{
			EventID: eventID, RunID: runID, LogicalOperation: logicalOp, Source: source,
			Target: target, Method: r.Method, NormalizedPath: rest, Attempt: attempt,
			MonotonicOffsetMs: offset, ActionID: actionID, Phase: phase, Result: result,
			StatusCode: status, GRPCStatus: grpcCode, CreatedAt: time.Now(),
		}
	}

	adm := s.run.admit(runID, sel)
	switch adm.kind {
	case admitRejected:
		// Never forwarded: a request of a run that is settling or has ended must not
		// reach upstream (DEMO-74).
		s.log.Info("request rejected", "run_id", runID, "method", r.Method, "target", target, "path", rest, "reason", adm.reason)
		s.fail(w, isGRPC, 503, "RUN_NOT_ADMITTING", adm.reason)
		return
	case admitPassThrough:
		ctx, cancel := context.WithTimeout(r.Context(), s.upstreamBound())
		defer cancel()
		offset := time.Since(s.startedAt).Milliseconds()
		if isGRPC {
			status, code, _ := s.forwardGRPC(w, r.WithContext(ctx), upstream, rest, nil)
			s.emit(event(newID(), offset, "", schema.PhaseResponse, schema.ResultForwarded, status, code))
			return
		}
		status, _ := s.forward(w, r.WithContext(ctx), upstream, rest)
		s.emit(event(newID(), offset, "", schema.PhaseResponse, schema.ResultForwarded, status, nil))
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
		s.fail(w, isGRPC, 400, "INVALID_BODY", "request body unreadable or larger than 1 MiB")
		return
	}
	r = r.WithContext(sc.ctx)
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	abort := func(stage string) {
		s.run.noteAborted(sc)
		s.log.Info("run ended; request not forwarded", "run_id", runID, "stage", stage,
			"method", r.Method, "target", target, "path", rest)
		s.fail(w, isGRPC, 503, "RUN_ENDED", fmt.Sprintf("run %s ended before the request was forwarded", runID))
	}
	// forwardRun relays the run request in the route's protocol (sent=false: the run
	// had already ended, nothing was forwarded).
	forwardRun := func() (status int, code *int, sent bool) {
		if isGRPC {
			return s.forwardGRPCRun(w, r, sc, upstream, rest, body)
		}
		status, sent = s.forwardRun(w, r, sc, upstream, rest)
		return status, nil, sent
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
			status, code, sent := forwardRun()
			if !sent {
				abort("an FR13 hold")
				return
			}
			s.emit(event(newID(), offset, iv.ID, schema.PhaseResponse, schema.ResultHeld, status, code))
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
		s.emit(event(eventID, offset, iv.ID, schema.PhaseFault, schema.ResultFaulted, iv.Action.StatusCode, nil))
		httpx.WriteError(w, iv.Action.StatusCode, "INJECTED_FAULT", "synthesized upstream error", "")
		return
	}
	if matched && iv.Action.Type == schema.ActionGRPCError {
		// FR15: the gRPC status is synthesized before the call reaches upstream.
		code := iv.Action.GRPCCode
		s.emit(event(eventID, offset, iv.ID, schema.PhaseFault, schema.ResultFaulted, http.StatusOK, &code))
		writeGRPCStatus(w, code, "injected fault")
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
		if isGRPC {
			s.grpcCallAndMaybeDrop(w, r, sc, upstream, rest, body, event(eventID, offset, "", schema.PhaseResponse, schema.ResultForwarded, 0, nil), iv.ID)
			return
		}
		s.proxyAndMaybeDrop(w, r, sc, upstream, rest, eventID, runID, logicalOp, source, target, attempt, offset, iv.ID)
		return
	}

	// Plain forward (including the delay case, after the delay above).
	status, code, sent := forwardRun()
	if !sent {
		abort("forwarding")
		return
	}
	s.emit(event(eventID, offset, actionID, schema.PhaseResponse, result, status, code))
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

	s.emit(schema.Event{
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
	s.emit(schema.Event{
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
	// The reverse proxy's director joins upstream.Path in front of this path itself;
	// joining it here as well doubled an upstream base path (DEMO-78).
	r.URL.Path = rest
	r.URL.RawPath = ""
	rp.ServeHTTP(rec, r)
	return rec.status, cutOff
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// emit records one journal event. It deliberately ignores the request's and the run's
// context: the journal must record what happened even after the run has ended.
func (s *server) emit(ev schema.Event) {
	s.metrics.event(ev)
	s.sink.Emit(context.Background(), ev)
}
