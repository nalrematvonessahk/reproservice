package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"reproservice/internal/schema"
)

// maxResponseBytes bounds every controller response body read by the CLI.
const maxResponseBytes = 1 << 20

// client is a deliberately small client for the five controller endpoints the CLI
// needs (docs/07-architecture.md "Черновой API"). Every request is bounded by
// reqTimeout in addition to the caller's context.
type client struct {
	base       string
	http       *http.Client
	reqTimeout time.Duration
}

func newClient(base string, reqTimeout time.Duration) *client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	// The controller listens on localhost only (NFR01); never route it through a proxy
	// picked up from the environment, which could silently reach another controller.
	tr.Proxy = nil
	return &client{
		base:       strings.TrimRight(base, "/"),
		reqTimeout: reqTimeout,
		http: &http.Client{
			Transport: tr,
			// Never follow redirects: following one would re-send POST /api/runs to
			// whatever the Location names, or talk to a different controller unnoticed.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// transportError: no complete HTTP response was received (connection refused or reset,
// request timeout, truncated body). For POST /api/runs it is ambiguous: the controller
// may have created the run.
type transportError struct {
	op  string
	err error
}

func (e *transportError) Error() string { return e.op + ": " + e.err.Error() }
func (e *transportError) Unwrap() error { return e.err }

// statusError: the controller answered with an HTTP status the operation does not
// accept. Code/Message/CorrelationID come from the controller's error envelope when
// the body is one.
type statusError struct {
	op            string
	status        int
	code          string
	message       string
	correlationID string
}

func (e *statusError) Error() string {
	s := fmt.Sprintf("%s: HTTP %d", e.op, e.status)
	if e.code != "" {
		s += " " + e.code
	}
	if e.message != "" {
		s += ": " + e.message
	}
	return s
}

// protocolError: a response with an accepted status whose body breaks the API contract.
type protocolError struct {
	op  string
	msg string
}

func (e *protocolError) Error() string { return e.op + ": " + e.msg }

func newStatusError(op string, status int, raw []byte) *statusError {
	e := &statusError{op: op, status: status}
	var env schema.APIError
	if json.Unmarshal(raw, &env) == nil {
		e.code, e.message, e.correlationID = env.Code, env.Message, env.CorrelationID
	}
	if e.message == "" {
		e.message = snippet(raw)
	}
	return e
}

func snippet(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}

func (c *client) do(ctx context.Context, op, method, path string, body []byte) (int, []byte, error) {
	rctx, cancel := context.WithTimeout(ctx, c.reqTimeout)
	defer cancel()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(rctx, method, c.base+path, rd)
	if err != nil {
		return 0, nil, &transportError{op: op, err: err}
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, &transportError{op: op, err: err}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return 0, nil, &transportError{op: op, err: fmt.Errorf("read response (HTTP %d): %w", resp.StatusCode, err)}
	}
	if len(raw) > maxResponseBytes {
		return resp.StatusCode, nil, &protocolError{op: op, msg: fmt.Sprintf("response body exceeds %d bytes", maxResponseBytes)}
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return resp.StatusCode, raw, &statusError{op: op, status: resp.StatusCode,
			message: "redirect refused (Location: " + resp.Header.Get("Location") + ")"}
	}
	return resp.StatusCode, raw, nil
}

func decode(op string, raw []byte, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return &protocolError{op: op, msg: "malformed JSON response: " + err.Error()}
	}
	return nil
}

func (c *client) health(ctx context.Context) error {
	const op = "GET /healthz"
	status, raw, err := c.do(ctx, op, "GET", "/healthz", nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return newStatusError(op, status, raw)
	}
	return nil
}

type versionResponse struct {
	SchemaVersion int    `json:"schema_version"`
	VersionID     string `json:"version_id"`
	ScenarioID    string `json:"scenario_id"`
}

func (c *client) createVersion(ctx context.Context, scenario []byte) (versionResponse, error) {
	const op = "POST /api/scenarios"
	var v versionResponse
	status, raw, err := c.do(ctx, op, "POST", "/api/scenarios", scenario)
	if err != nil {
		return v, err
	}
	if status != http.StatusOK {
		return v, newStatusError(op, status, raw)
	}
	if err := decode(op, raw, &v); err != nil {
		return v, err
	}
	if v.SchemaVersion != schema.SchemaVersion {
		return v, &protocolError{op: op, msg: fmt.Sprintf("schema_version %d, expected %d", v.SchemaVersion, schema.SchemaVersion)}
	}
	if v.VersionID == "" {
		return v, &protocolError{op: op, msg: "response has no version_id"}
	}
	return v, nil
}

// createRun starts a run of every intervention in the version. On 202 it returns the
// new run ID. On 200 the controller replayed an earlier request with the same
// idempotency key and returns that run, which the caller must check is really its own.
func (c *client) createRun(ctx context.Context, versionID, key string) (string, *schema.Run, error) {
	const op = "POST /api/runs"
	body, err := json.Marshal(map[string]string{"version_id": versionID, "idempotency_key": key})
	if err != nil {
		return "", nil, err
	}
	status, raw, err := c.do(ctx, op, "POST", "/api/runs", body)
	if err != nil {
		return "", nil, err
	}
	switch status {
	case http.StatusAccepted:
		var out struct {
			RunID string `json:"run_id"`
		}
		if err := decode(op, raw, &out); err != nil {
			return "", nil, err
		}
		if out.RunID == "" {
			return "", nil, &protocolError{op: op, msg: "202 response has no run_id"}
		}
		return out.RunID, nil, nil
	case http.StatusOK:
		var r schema.Run
		if err := decode(op, raw, &r); err != nil {
			return "", nil, err
		}
		return r.RunID, &r, nil
	default:
		return "", nil, newStatusError(op, status, raw)
	}
}

func (c *client) getRun(ctx context.Context, runID string) (schema.Run, error) {
	const op = "GET /api/runs/{id}"
	var r schema.Run
	status, raw, err := c.do(ctx, op, "GET", "/api/runs/"+url.PathEscape(runID), nil)
	if err != nil {
		return r, err
	}
	if status != http.StatusOK {
		return r, newStatusError(op, status, raw)
	}
	err = decode(op, raw, &r)
	return r, err
}

type cancelResponse struct {
	Status string `json:"status"`
	State  string `json:"state"`
}

func (c *client) cancelRun(ctx context.Context, runID string) (cancelResponse, error) {
	const op = "POST /api/runs/{id}/cancel"
	var out cancelResponse
	status, raw, err := c.do(ctx, op, "POST", "/api/runs/"+url.PathEscape(runID)+"/cancel", nil)
	if err != nil {
		return out, err
	}
	if status != http.StatusOK {
		return out, newStatusError(op, status, raw)
	}
	if err := decode(op, raw, &out); err != nil {
		return out, err
	}
	if out.Status != "cancel_requested" && out.Status != "not_running" {
		return out, &protocolError{op: op, msg: fmt.Sprintf("unknown cancel status %q", out.Status)}
	}
	return out, nil
}
