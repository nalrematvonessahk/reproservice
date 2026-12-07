package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"reproservice/internal/schema"
)

// ProxyClient talks to the proxy's admin API to scope fault injection to the
// currently active run (docs/07-architecture.md: one run occupies the stand at a time)
// and to end that scope safely (DEMO-74: settle, finish/abort, recovery).
type ProxyClient struct {
	baseURL string
	client  *http.Client
}

// proxyCallMargin is added to the wait a call asks the proxy for, to cover the round
// trip; a proxy that does not answer within wait + margin is treated as unavailable.
const proxyCallMargin = 3 * time.Second

// proxyFinishWait is how long the proxy may wait for an ended run's handlers to return
// (see proxy activeRun.terminate).
const proxyFinishWait = 5 * time.Second

func NewProxyClient(baseURL string) *ProxyClient {
	// No client-wide timeout: every call sets its own bound from the wait it requests.
	return &ProxyClient{baseURL: strings.TrimRight(baseURL, "/"), client: &http.Client{}}
}

// ProxySettle is the proxy's answer to settle: whether no request of the run is in
// flight any more, how many still are, how many arrived after admission closed, and
// how many upstream calls ended without a known outcome.
type ProxySettle struct {
	Settled      bool `json:"settled"`
	Pending      int  `json:"pending"`
	LateRejected int  `json:"late_rejected"`
	Ambiguous    int  `json:"ambiguous"`
}

// ProxyFinish is the proxy's report when a run's scope ends: how many times each
// activated intervention's selector matched and how many matches were released without
// the fault because a predecessor had not executed (FR03, FR13), plus what happened to
// the run's requests -- still in flight after the bounded wait (Pending), rejected
// because they arrived after admission closed (LateRejected), ended by the run's end
// before being sent upstream (Aborted), or cut off by the upstream timeout with an
// unknown outcome (Ambiguous).
type ProxyFinish struct {
	Fired        map[string]int
	Blocked      map[string]int
	Pending      int
	LateRejected int
	Aborted      int
	Ambiguous    int
}

func (p *ProxyClient) call(ctx context.Context, method, path string, body any, bound time.Duration, out any) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.baseURL+path, rd)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 && out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode response: %w", err)
		}
	}
	return resp.StatusCode, nil
}

func (p *ProxyClient) Activate(runID string, interventions []schema.Intervention) error {
	status, err := p.call(context.Background(), "POST", "/admin/runs/"+url.PathEscape(runID)+"/activate",
		map[string]any{"interventions": interventions}, proxyCallMargin, nil)
	if err != nil {
		return fmt.Errorf("proxyclient: activate: %w", err)
	}
	if status == 409 {
		return fmt.Errorf("proxyclient: stand busy with another run")
	}
	if status != 200 {
		return fmt.Errorf("proxyclient: activate returned %d", status)
	}
	return nil
}

// Settle closes admission for runID and waits up to timeout until none of its requests
// is in flight. Cancelling ctx abandons the wait (the caller then ends the run).
func (p *ProxyClient) Settle(ctx context.Context, runID string, timeout time.Duration) (ProxySettle, error) {
	var out ProxySettle
	status, err := p.call(ctx, "POST", fmt.Sprintf("/admin/runs/%s/settle?timeout_ms=%d", url.PathEscape(runID), timeout.Milliseconds()),
		nil, timeout+proxyCallMargin, &out)
	if err != nil {
		return ProxySettle{}, fmt.Errorf("proxyclient: settle: %w", err)
	}
	if status != 200 {
		return ProxySettle{}, fmt.Errorf("proxyclient: settle returned %d", status)
	}
	return out, nil
}

// Deactivate ends the run's fault scope: the proxy stops everything of the run still
// in flight and reports the match counts. Callers treat fired != 1 or blocked > 0 as
// INAPPLICABLE (FR03, FR13).
func (p *ProxyClient) Deactivate(runID string) (ProxyFinish, error) {
	var out struct {
		Fired        *map[string]int `json:"fired"`
		Blocked      map[string]int  `json:"blocked"`
		Pending      *int            `json:"pending"`
		LateRejected int             `json:"late_rejected"`
		Aborted      int             `json:"aborted"`
		Ambiguous    int             `json:"ambiguous"`
	}
	status, err := p.call(context.Background(), "DELETE",
		fmt.Sprintf("/admin/runs/%s/activate?wait_ms=%d", url.PathEscape(runID), proxyFinishWait.Milliseconds()),
		nil, proxyFinishWait+proxyCallMargin, &out)
	if err != nil {
		return ProxyFinish{}, fmt.Errorf("proxyclient: deactivate: %w", err)
	}
	if status != 200 {
		return ProxyFinish{}, fmt.Errorf("proxyclient: deactivate returned %d", status)
	}
	if out.Fired == nil || *out.Fired == nil {
		// An incompatible/older proxy: surface an infrastructure error, never a
		// scenario verdict (every intervention would otherwise look "not matched").
		return ProxyFinish{}, fmt.Errorf("proxyclient: deactivate response has no match counts (incompatible proxy build?)")
	}
	if out.Pending == nil {
		// A proxy without run lifecycle tracking cannot say whether the run's requests
		// have stopped, so isolation cannot be established.
		return ProxyFinish{}, fmt.Errorf("proxyclient: deactivate response has no in-flight count (incompatible proxy build?)")
	}
	return ProxyFinish{Fired: *out.Fired, Blocked: out.Blocked, Pending: *out.Pending,
		LateRejected: out.LateRejected, Aborted: out.Aborted, Ambiguous: out.Ambiguous}, nil
}

// AbortActive ends whatever run the proxy has active and waits until no run request
// is in flight; it returns the ended run ("" if none) and how many requests were still
// in flight when the proxy stopped waiting.
func (p *ProxyClient) AbortActive() (string, int, error) {
	var out struct {
		AbortedRun string `json:"aborted_run"`
		Pending    *int   `json:"pending"`
	}
	status, err := p.call(context.Background(), "POST", fmt.Sprintf("/admin/abort-active?wait_ms=%d", proxyFinishWait.Milliseconds()),
		nil, proxyFinishWait+proxyCallMargin, &out)
	if err != nil {
		return "", 0, fmt.Errorf("proxyclient: abort active run: %w", err)
	}
	if status != 200 || out.Pending == nil {
		return "", 0, fmt.Errorf("proxyclient: abort active run returned %d (incompatible proxy build?)", status)
	}
	return out.AbortedRun, *out.Pending, nil
}
