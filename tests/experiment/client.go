package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client talks to the controller's public API only (docs/07-architecture.md "Черновой API").
type Client struct {
	base string
	http *http.Client
	// reqTimeout bounds every request except /reduce, so a hung controller turns into a
	// recorded HTTP_TIMEOUT instead of a harness that waits forever.
	reqTimeout time.Duration
	// busyWait bounds how long a 409 STAND_BUSY is retried. The controller releases the
	// stand just after it reports a run or reduction finished, and after an aborted
	// reduction it may still be finishing the current candidate (checkout up to 15 s plus
	// bookkeeping up to 10 s); retrying absorbs that. A stand that stays busy longer
	// means someone else is using it, which is reported as an infrastructure problem.
	busyWait time.Duration
	// BusyRetries counts absorbed 409s (recorded per trial for transparency).
	BusyRetries int
}

func NewClient(base string) *Client {
	return &Client{base: strings.TrimRight(base, "/"), http: &http.Client{}, reqTimeout: 30 * time.Second, busyWait: 60 * time.Second}
}

// APIError is a non-success HTTP response from the controller.
type APIError struct {
	Status int
	Code   string
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("controller returned %d %s: %s", e.Status, e.Code, truncate(e.Body, 300))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// do sends one request. timeout > 0 bounds it; 0 leaves only the caller's context
// (used by /reduce, which has its own, longer deadline).
func (c *Client) do(ctx context.Context, method, path string, body any) (int, []byte, error) {
	return c.doT(ctx, method, path, body, c.reqTimeout)
}

func (c *Client) doT(ctx context.Context, method, path string, body any, timeout time.Duration) (int, []byte, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	var rd io.Reader
	if body != nil {
		switch b := body.(type) {
		case []byte:
			rd = bytes.NewReader(b)
		default:
			enc, err := json.Marshal(b)
			if err != nil {
				return 0, nil, err
			}
			rd = bytes.NewReader(enc)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	return resp.StatusCode, raw, err
}

func apiErr(status int, raw []byte) error {
	var e struct {
		Code string `json:"code"`
	}
	json.Unmarshal(raw, &e)
	return &APIError{Status: status, Code: e.Code, Body: string(raw)}
}

// standBusy tells contention apart from the controller's other 409 (ENVIRONMENT_MISMATCH).
func standBusy(raw []byte) bool {
	var e struct {
		Code string `json:"code"`
	}
	return json.Unmarshal(raw, &e) == nil && e.Code == "STAND_BUSY"
}

// doRetryBusy repeats a request while the controller answers 409 STAND_BUSY, up to busyWait.
func (c *Client) doRetryBusy(ctx context.Context, method, path string, body any, timeout time.Duration) (int, []byte, error) {
	deadline := time.Now().Add(c.busyWait)
	for {
		status, raw, err := c.doT(ctx, method, path, body, timeout)
		if err != nil || status != http.StatusConflict || !standBusy(raw) || time.Now().After(deadline) {
			return status, raw, err
		}
		c.BusyRetries++
		select {
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// CheckIdentity verifies that base URL is really the ReproService controller and not
// another process on that port (on macOS, AirPlay answers 403 on :7000): /healthz must be
// 200 and an unknown run must produce the controller's own JSON error code.
func (c *Client) CheckIdentity(ctx context.Context) error {
	status, raw, err := c.do(ctx, "GET", "/healthz", nil)
	if err != nil {
		return fmt.Errorf("controller identity: %w", err)
	}
	if status != 200 {
		return fmt.Errorf("controller identity: GET /healthz returned %d (another process on this port?): %s", status, truncate(string(raw), 120))
	}
	status, raw, err = c.do(ctx, "GET", "/api/runs/harness-identity-probe", nil)
	if err != nil {
		return fmt.Errorf("controller identity: %w", err)
	}
	var e struct {
		Code          string `json:"code"`
		CorrelationID string `json:"correlation_id"`
	}
	if status != 404 || json.Unmarshal(raw, &e) != nil || e.Code != "RUN_NOT_FOUND" || e.CorrelationID == "" {
		return fmt.Errorf("controller identity: unexpected response to unknown run (%d): %s", status, truncate(string(raw), 120))
	}
	return nil
}

func (c *Client) CreateVersion(ctx context.Context, scenario []byte) (string, []byte, error) {
	status, raw, err := c.do(ctx, "POST", "/api/scenarios", scenario)
	if err != nil {
		return "", raw, err
	}
	if status != 200 {
		return "", raw, apiErr(status, raw)
	}
	var out struct {
		VersionID string `json:"version_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.VersionID == "" {
		return "", raw, fmt.Errorf("create version: no version_id in %s", truncate(string(raw), 200))
	}
	return out.VersionID, raw, nil
}

// errIdempotentReplay means the controller treated a run request as a repeat of an earlier
// one. The harness never reuses idempotency keys, so this signals a duplicated trial.
var errIdempotentReplay = errors.New("controller returned an existing run for this idempotency key (duplicate request)")

// CreateRun starts a run. active == nil runs every intervention of the version; a
// non-nil (possibly empty) slice runs exactly those interventions.
func (c *Client) CreateRun(ctx context.Context, versionID, key string, active []string) (string, error) {
	body := map[string]any{"version_id": versionID, "idempotency_key": key}
	if active != nil {
		body["active_intervention_ids"] = active
	}
	status, raw, err := c.doRetryBusy(ctx, "POST", "/api/runs", body, c.reqTimeout)
	if err != nil {
		return "", err
	}
	if status == 200 {
		return "", errIdempotentReplay
	}
	if status != 202 {
		return "", apiErr(status, raw)
	}
	var out struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.RunID == "" {
		return "", fmt.Errorf("create run: no run_id in %s", truncate(string(raw), 200))
	}
	return out.RunID, nil
}

// RunView is the subset of GET /api/runs/{id} the harness uses.
type RunView struct {
	RunID      string    `json:"run_id"`
	State      string    `json:"state"`
	Outcome    string    `json:"outcome"`
	StopReason string    `json:"stop_reason"`
	ActiveIDs  []string  `json:"active_intervention_ids"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func terminalState(s string) bool { return s == "COMPLETED" || s == "INFRA_ERROR" || s == "CANCELLED" }

func (c *Client) GetRun(ctx context.Context, id string) (RunView, []byte, error) {
	status, raw, err := c.do(ctx, "GET", "/api/runs/"+id, nil)
	if err != nil {
		return RunView{}, raw, err
	}
	if status != 200 {
		return RunView{}, raw, apiErr(status, raw)
	}
	var v RunView
	err = json.Unmarshal(raw, &v)
	return v, raw, err
}

// errRunWaitTimeout: the run did not reach a terminal state in time (it was then cancelled).
var errRunWaitTimeout = errors.New("run did not finish within run_timeout_seconds")

// WaitRun polls until the run is terminal. On timeout it asks the controller to cancel
// and waits a little longer for the stand to be released before reporting the timeout.
func (c *Client) WaitRun(ctx context.Context, id string, timeout time.Duration) (RunView, []byte, error) {
	deadline := time.Now().Add(timeout)
	for {
		v, raw, err := c.GetRun(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				c.Cancel(context.WithoutCancel(ctx), id)
			}
			return v, raw, err
		}
		if terminalState(v.State) {
			return v, raw, nil
		}
		if time.Now().After(deadline) {
			c.Cancel(context.WithoutCancel(ctx), id)
			grace := time.Now().Add(20 * time.Second)
			for time.Now().Before(grace) {
				if v2, raw2, err := c.GetRun(context.WithoutCancel(ctx), id); err == nil && terminalState(v2.State) {
					return v2, raw2, errRunWaitTimeout
				}
				time.Sleep(250 * time.Millisecond)
			}
			return v, raw, errRunWaitTimeout
		}
		select {
		case <-ctx.Done():
			// Interrupted while the run is still executing: ask the controller to stop it
			// (bounded, detached from the cancelled context) so the stand is not left busy.
			c.Cancel(context.WithoutCancel(ctx), id)
			return v, raw, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func (c *Client) Cancel(ctx context.Context, id string) error {
	status, raw, err := c.do(ctx, "POST", "/api/runs/"+id+"/cancel", nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return apiErr(status, raw)
	}
	return nil
}

func (c *Client) Export(ctx context.Context, id string) ([]byte, error) {
	status, raw, err := c.do(ctx, "GET", "/api/runs/"+id+"/export", nil)
	if err != nil {
		return raw, err
	}
	if status != 200 {
		return raw, apiErr(status, raw)
	}
	return raw, nil
}

// ReductionView mirrors schema.Reduction (the /reduce and /api/reductions/{id} body).
// Pointer fields stay nil when the controller did not send them, so a missing value is
// never mistaken for zero.
type ReductionView struct {
	ReductionID      string   `json:"reduction_id"`
	RunID            string   `json:"run_id"`
	Algorithm        string   `json:"algorithm"`
	State            string   `json:"state"`
	Accepted         []string `json:"accepted_intervention_ids"`
	Confirmed        *bool    `json:"confirmed"`
	OneMinimal       *bool    `json:"one_minimal"`
	Unstable         *bool    `json:"unstable"`
	RunsUsed         *int     `json:"runs_used"`
	MaxRuns          *int     `json:"max_runs"`
	MaxSeconds       *int     `json:"max_seconds"`
	ConfirmationRuns *int     `json:"confirmation_runs"`
	CacheHits        *int     `json:"cache_hits"`
	SkippedInvalid   *int     `json:"skipped_invalid"`
	StopReason       string   `json:"stop_reason"`
	Error            string   `json:"error"`
	DurationMs       *int64   `json:"duration_ms"`
}

// Reduce runs one synchronous reduction. The request has its own timeout (the controller
// cancels the reduction if the client disconnects, so this must exceed the budget).
func (c *Client) Reduce(ctx context.Context, runID, algorithm string, timeout time.Duration) (ReductionView, []byte, error) {
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	status, raw, err := c.doRetryBusy(rctx, "POST", "/api/runs/"+runID+"/reduce", map[string]string{"algorithm": algorithm}, 0)
	if err != nil {
		if ctx.Err() == nil && errors.Is(rctx.Err(), context.DeadlineExceeded) {
			return ReductionView{}, raw, fmt.Errorf("%w after %s", errReduceTimeout, timeout)
		}
		return ReductionView{}, raw, err
	}
	if status != 200 {
		return ReductionView{}, raw, apiErr(status, raw)
	}
	var v ReductionView
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, raw, fmt.Errorf("decode reduction: %w", err)
	}
	return v, raw, nil
}

var errReduceTimeout = errors.New("reduce request timed out")

func (c *Client) GetReduction(ctx context.Context, id string) (ReductionView, []byte, error) {
	status, raw, err := c.do(ctx, "GET", "/api/reductions/"+id, nil)
	if err != nil {
		return ReductionView{}, raw, err
	}
	if status != 200 {
		return ReductionView{}, raw, apiErr(status, raw)
	}
	var v ReductionView
	err = json.Unmarshal(raw, &v)
	return v, raw, err
}
