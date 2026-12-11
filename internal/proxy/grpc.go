package proxy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"reproservice/internal/schema"
)

// FR15: unary gRPC calls between services of the system under test can be faulted like
// HTTP calls. A gRPC client cannot put a route prefix in front of its method path, so
// each gRPC route gets its own listener: the client dials that listener instead of the
// service, and everything arriving there belongs to the route's target. The selector is
// the same as for HTTP: method "POST" and the gRPC method path
// ("/pkg.Service/Method") as normalized_path.
//
// Only unary calls are supported. The proxy buffers the request and the response
// (both capped at maxRunRequestBody), which is what lets it decide after the upstream
// call whether to relay or drop the response (ADR-001).

// grpcRoute is one gRPC target: where the proxy listens for it and where it forwards.
type grpcRoute struct {
	Target   string
	Listen   string   // e.g. ":9100"
	Upstream *url.URL // http://host:port, spoken as HTTP/2 without TLS (h2c)
}

// gRPC status codes used by the proxy itself (google.golang.org/grpc/codes values;
// written as numbers because they go into a header, not through a gRPC library).
const (
	grpcOK          = 0
	grpcInternal    = 13
	grpcUnavailable = 14
)

// parseGRPCRoutes reads GRPC_ROUTES: "target@listen=host:port,...", for example
// "ledger@:9100=ledger:9200". An empty value means no gRPC routes.
func parseGRPCRoutes(spec string, httpRoutes map[string]*url.URL) ([]grpcRoute, error) {
	var out []grpcRoute
	seenTarget, seenListen := map[string]bool{}, map[string]bool{}
	for _, entry := range strings.Split(spec, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		head, upstream, ok := strings.Cut(entry, "=")
		target, listen, ok2 := strings.Cut(head, "@")
		if !ok || !ok2 {
			return nil, fmt.Errorf("GRPC_ROUTES entry %q: want target@listen=host:port", entry)
		}
		target, listen, upstream = strings.TrimSpace(target), strings.TrimSpace(listen), strings.TrimSpace(upstream)
		switch {
		case !targetPattern.MatchString(target):
			return nil, fmt.Errorf("GRPC_ROUTES entry %q: target must match %s", entry, targetPattern)
		case reservedTarget[target]:
			return nil, fmt.Errorf("GRPC_ROUTES entry %q: target %q is reserved", entry, target)
		case seenTarget[target] || httpRoutes[target] != nil:
			return nil, fmt.Errorf("GRPC_ROUTES entry %q: duplicate target %q", entry, target)
		case seenListen[listen]:
			return nil, fmt.Errorf("GRPC_ROUTES entry %q: listen address %q used twice", entry, listen)
		}
		if _, port, err := net.SplitHostPort(listen); err != nil || port == "" {
			return nil, fmt.Errorf("GRPC_ROUTES entry %q: listen %q must be [host]:port", entry, listen)
		}
		if host, port, err := net.SplitHostPort(upstream); err != nil || host == "" || port == "" {
			return nil, fmt.Errorf("GRPC_ROUTES entry %q: upstream %q must be host:port", entry, upstream)
		}
		seenTarget[target], seenListen[listen] = true, true
		out = append(out, grpcRoute{Target: target, Listen: listen, Upstream: &url.URL{Scheme: "http", Host: upstream}})
	}
	return out, nil
}

// h2cTransport speaks HTTP/2 without TLS to gRPC upstreams (prior knowledge, as gRPC
// clients do).
func h2cTransport() *http.Transport {
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	return &http.Transport{Protocols: &p}
}

// grpcHandler serves one gRPC route's listener.
func (s *server) grpcHandler(target string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/grpc") {
			http.Error(w, "this port serves gRPC only", http.StatusUnsupportedMediaType)
			return
		}
		s.serve(w, r, target, r.URL.Path, true)
	})
}

// grpcResult is a completed upstream gRPC call, held until the proxy decides whether
// the caller gets it.
type grpcResult struct {
	status  int // HTTP status of the HTTP/2 response (200 for any gRPC answer)
	code    int // grpc-status
	header  http.Header
	body    []byte
	trailer http.Header
}

// callGRPC performs the upstream call and reads the whole response. cutOff reports a
// call ended by ctx (cancelled or timed out): it may or may not have reached the
// service's database.
func (s *server) callGRPC(ctx context.Context, r *http.Request, upstream *url.URL, path string, body []byte) (res *grpcResult, cutOff bool, err error) {
	out, err := http.NewRequestWithContext(ctx, http.MethodPost, upstream.String()+path, bytes.NewReader(body))
	if err != nil {
		return nil, false, err
	}
	out.Header = r.Header.Clone()
	out.ContentLength = int64(len(body))
	resp, err := s.grpcClient().Do(out)
	if err != nil {
		return nil, ctx.Err() != nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxRunRequestBody+1))
	if err != nil {
		return nil, ctx.Err() != nil, err
	}
	if len(respBody) > maxRunRequestBody {
		return nil, false, fmt.Errorf("upstream response larger than %d bytes", maxRunRequestBody)
	}
	res = &grpcResult{status: resp.StatusCode, header: resp.Header, body: respBody, trailer: resp.Trailer}
	res.code = grpcCodeOf(resp.Header, resp.Trailer, resp.StatusCode)
	return res, false, nil
}

// grpcCodeOf reads grpc-status from the trailers, or from the headers of a
// trailers-only response. A response without one is not a valid gRPC answer: it counts
// as UNKNOWN (2), unless the HTTP status already says the call failed.
func grpcCodeOf(header, trailer http.Header, httpStatus int) int {
	for _, h := range []http.Header{trailer, header} {
		if v := h.Get("Grpc-Status"); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				return n
			}
		}
	}
	if httpStatus != http.StatusOK {
		return grpcUnavailable
	}
	return 2 // UNKNOWN
}

// relay writes a completed upstream call to the caller, trailers included.
func relayGRPC(w http.ResponseWriter, res *grpcResult) {
	h := w.Header()
	for k, vs := range res.header {
		h[k] = append([]string(nil), vs...)
	}
	for k := range res.trailer {
		h.Add("Trailer", k)
	}
	w.WriteHeader(res.status)
	w.Write(res.body)
	for k, vs := range res.trailer {
		h[k] = append([]string(nil), vs...)
	}
}

// writeGRPCStatus answers a call with a status and no message (a trailers-only
// response), the way a gRPC server reports an error.
func writeGRPCStatus(w http.ResponseWriter, code int, msg string) {
	h := w.Header()
	h.Set("Content-Type", "application/grpc")
	h.Set("Grpc-Status", strconv.Itoa(code))
	if msg != "" {
		h.Set("Grpc-Message", grpcPercentEncode(msg))
	}
	w.WriteHeader(http.StatusOK)
}

// grpcPercentEncode encodes grpc-message as the gRPC HTTP/2 protocol requires.
func grpcPercentEncode(msg string) string {
	var b strings.Builder
	for i := 0; i < len(msg); i++ {
		c := msg[i]
		if c >= 0x20 && c <= 0x7e && c != '%' {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// grpcCodeForHTTP maps a failure the proxy reports itself (route, admission, body,
// upstream) to a gRPC status: the caller is a gRPC client and must get one.
func grpcCodeForHTTP(httpStatus int) int {
	if httpStatus >= 500 {
		return grpcUnavailable
	}
	return grpcInternal
}

func (s *server) grpcClient() *http.Client {
	s.grpcOnce.Do(func() { s.grpcHTTP = &http.Client{Transport: h2cTransport()} })
	return s.grpcHTTP
}

// forwardGRPC relays one unary call and reports what the caller got. body nil means
// "read it from r". cutOff: see callGRPC.
func (s *server) forwardGRPC(w http.ResponseWriter, r *http.Request, upstream *url.URL, path string, body []byte) (status int, code *int, cutOff bool) {
	if body == nil {
		b, err := io.ReadAll(io.LimitReader(r.Body, maxRunRequestBody+1))
		if err != nil || len(b) > maxRunRequestBody {
			c := grpcInternal
			writeGRPCStatus(w, c, "INVALID_BODY: request body unreadable or larger than 1 MiB")
			return http.StatusOK, &c, false
		}
		body = b
	}
	res, cutOff, err := s.callGRPC(r.Context(), r, upstream, path, body)
	if err != nil {
		c := grpcUnavailable
		writeGRPCStatus(w, c, "UPSTREAM_UNAVAILABLE: "+err.Error())
		return http.StatusBadGateway, &c, cutOff
	}
	relayGRPC(w, res)
	c := res.code
	return res.status, &c, false
}

// forwardGRPCRun is forwardRun for a gRPC route: it forwards unless the run has ended
// (sent=false), and counts a call cut off by the upstream timeout as ambiguous.
func (s *server) forwardGRPCRun(w http.ResponseWriter, r *http.Request, sc *runScope, upstream *url.URL, path string, body []byte) (status int, code *int, sent bool) {
	if sc.ctx.Err() != nil {
		return 0, nil, false
	}
	ctx, cancel := s.upstreamCtx(sc)
	defer cancel()
	status, code, cutOff := s.forwardGRPC(w, r.WithContext(ctx), upstream, path, body)
	if cutOff {
		s.run.noteAmbiguous(sc)
	}
	return status, code, true
}

// grpcCallAndMaybeDrop is FR05 for a unary gRPC call (ADR-001): the proxy completes the
// call, records it, and only if it succeeded (grpc-status OK) resets the caller's
// HTTP/2 stream instead of answering. The service has done the work; the client sees a
// transport error and cannot tell whether it happened. fwd is the event of the upstream
// call, completed here with its statuses.
func (s *server) grpcCallAndMaybeDrop(w http.ResponseWriter, r *http.Request, sc *runScope, upstream *url.URL, path string, body []byte, fwd schema.Event, actionID string) {
	if sc.ctx.Err() != nil {
		s.run.noteAborted(sc)
		writeGRPCStatus(w, grpcUnavailable, fmt.Sprintf("RUN_ENDED: run %s ended before the request was forwarded", fwd.RunID))
		return
	}
	ctx, cancel := s.upstreamCtx(sc)
	defer cancel()
	res, cutOff, err := s.callGRPC(ctx, r, upstream, path, body)
	if err != nil {
		if cutOff {
			s.run.noteAmbiguous(sc)
		}
		writeGRPCStatus(w, grpcUnavailable, "UPSTREAM_UNAVAILABLE: "+err.Error())
		return
	}
	code := res.code
	fwd.StatusCode, fwd.GRPCStatus, fwd.CreatedAt = res.status, &code, time.Now()
	s.emit(fwd)

	if res.status != http.StatusOK || code != grpcOK {
		// The action fires only after success (FR05); failures go through untouched.
		relayGRPC(w, res)
		return
	}
	drop := fwd
	drop.EventID, drop.ParentEventID = newID(), fwd.EventID
	drop.MonotonicOffsetMs = time.Since(s.startedAt).Milliseconds()
	drop.ActionID, drop.Phase, drop.Result = actionID, schema.PhaseFault, schema.ResultDropped
	drop.CreatedAt = time.Now()
	s.emit(drop)

	// net/http resets the stream (RST_STREAM) when a handler aborts with
	// ErrAbortHandler; the deferred run bookkeeping in serve still runs.
	panic(http.ErrAbortHandler)
}

// grpcServer is the HTTP/2-only (h2c) server of one gRPC route's listener. Like the
// data plane it has no write timeout: a delay fault holds the response for delay_ms.
func (s *server) grpcServer(target string, log *slog.Logger) *http.Server {
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	return &http.Server{
		Handler:           s.grpcHandler(target),
		Protocols:         &p,
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}

// checkProtocols rejects an intervention whose action does not exist in its target's
// protocol: grpc_error on an HTTP target, http_error on a gRPC target. Applying either
// would be a guess (FR15).
func checkProtocols(ivs []schema.Intervention, grpcTargets map[string]*url.URL) error {
	for _, iv := range ivs {
		_, isGRPC := grpcTargets[iv.Selector.Target]
		switch {
		case iv.Action.Type == schema.ActionGRPCError && !isGRPC:
			return fmt.Errorf("intervention %s: grpc_error needs a gRPC target, %q is not one", iv.ID, iv.Selector.Target)
		case iv.Action.Type == schema.ActionHTTPError && isGRPC:
			return fmt.Errorf("intervention %s: http_error cannot apply to gRPC target %q; use grpc_error", iv.ID, iv.Selector.Target)
		}
	}
	return nil
}
