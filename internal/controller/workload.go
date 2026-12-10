package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
)

// The workload is the business operation a run executes against the system under
// test: one HTTP request that starts the flow the scenario's interventions target. It
// stands in for the "test driver" of docs/07-architecture.md: deterministic, one
// request per run, no load generation.
//
// The stand operator describes the request in a workload profile (WORKLOAD_PROFILE, a
// JSON file read once at controller start); unset means the demo checkout. Scenarios
// and the API cannot change it (ADR-004). The only values the controller fills in are
// the placeholders below, so a run can be tied to the rows it writes:
//
//	{{run_id}}            the run id; also the correlation key the oracle queries
//	                      and the value the run fence admits (internal/runner)
//	{{logical_operation}} the scenario's logical operation (first intervention's
//	                      selector, or the scenario id when it has none)
//
// Placeholders are replaced in the URL (path-escaped), header values and every string
// of the JSON body. Any other {{...}} is rejected when the profile is loaded.

// WorkloadProfile is the operator's description of the run's request.
type WorkloadProfile struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	// Body is a JSON document sent as the request body; absent means no body.
	Body json.RawMessage `json:"body,omitempty"`
	// FailureStatus is the lowest HTTP status that counts as a failed operation
	// (OTHER_FAILURE unless the invariant says otherwise). 0 means 500.
	FailureStatus int `json:"failure_status,omitempty"`
}

var (
	placeholderRe   = regexp.MustCompile(`\{\{[^{}]*\}\}`)
	knownPlaceholds = map[string]bool{"{{run_id}}": true, "{{logical_operation}}": true}
	headerNameRe    = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
	methodRe        = regexp.MustCompile(`^[A-Z]+$`)
)

// DefaultWorkload is the demo stand's checkout on the orders service at ordersURL.
func DefaultWorkload(ordersURL string) WorkloadProfile {
	return WorkloadProfile{
		Method: "POST",
		URL:    strings.TrimRight(ordersURL, "/") + "/checkout",
		Body: json.RawMessage(`{"order_id":"{{run_id}}","logical_operation":"{{logical_operation}}",` +
			`"run_id":"{{run_id}}","amount_cents":1999,"sku":"sku-demo-1"}`),
	}
}

// LoadWorkload reads the operator's workload profile, or returns def when path is
// empty. An unreadable or invalid profile is an error: the controller does not start.
func LoadWorkload(path string, def WorkloadProfile) (WorkloadProfile, error) {
	if path == "" {
		return def, def.validate()
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return WorkloadProfile{}, fmt.Errorf("workload: read profile: %w", err)
	}
	p, err := ParseWorkload(b)
	if err != nil {
		return WorkloadProfile{}, fmt.Errorf("workload: profile %s: %w", path, err)
	}
	return p, nil
}

// ParseWorkload validates a workload profile document.
func ParseWorkload(b []byte) (WorkloadProfile, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var p WorkloadProfile
	if err := dec.Decode(&p); err != nil {
		return WorkloadProfile{}, fmt.Errorf("parse: %w", err)
	}
	return p, p.validate()
}

func (p WorkloadProfile) validate() error {
	if !methodRe.MatchString(p.Method) {
		return fmt.Errorf("method %q must be an upper-case HTTP method", p.Method)
	}
	if err := checkPlaceholders("url", p.URL); err != nil {
		return err
	}
	u, err := url.Parse(placeholderRe.ReplaceAllString(p.URL, "x"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("url %q must be an absolute http(s) URL", p.URL)
	}
	for name, v := range p.Headers {
		if !headerNameRe.MatchString(name) {
			return fmt.Errorf("header name %q is not a valid HTTP header name", name)
		}
		if strings.ContainsAny(v, "\r\n") {
			return fmt.Errorf("header %s: value must be one line", name)
		}
		if err := checkPlaceholders("header "+name, v); err != nil {
			return err
		}
	}
	if len(p.Body) > 0 {
		var doc any
		if err := json.Unmarshal(p.Body, &doc); err != nil {
			return fmt.Errorf("body is not valid JSON: %w", err)
		}
		if err := checkPlaceholders("body", string(p.Body)); err != nil {
			return err
		}
	}
	if p.FailureStatus != 0 && (p.FailureStatus < 200 || p.FailureStatus > 599) {
		return fmt.Errorf("failure_status %d must be between 200 and 599", p.FailureStatus)
	}
	return nil
}

func checkPlaceholders(where, s string) error {
	for _, ph := range placeholderRe.FindAllString(s, -1) {
		if !knownPlaceholds[ph] {
			return fmt.Errorf("%s: unknown placeholder %s (known: {{run_id}}, {{logical_operation}})", where, ph)
		}
	}
	return nil
}

// WorkloadClient executes the profile's request for a run.
type WorkloadClient struct {
	p      WorkloadProfile
	client *http.Client
}

func NewWorkloadClient(p WorkloadProfile) *WorkloadClient {
	// No client timeout: the orchestrator bounds the call with the checkout window, and
	// a timeout must surface as context.DeadlineExceeded so it is classified TIMEOUT.
	return &WorkloadClient{p: p, client: &http.Client{}}
}

// Execute sends the request. A transport error or a status at or above the profile's
// failure status is returned as an error; the response body is otherwise ignored (the
// oracle judges the outcome from the database, not from this answer).
func (c *WorkloadClient) Execute(ctx context.Context, runID, logicalOperation string) error {
	plain := strings.NewReplacer("{{run_id}}", runID, "{{logical_operation}}", logicalOperation)
	escaped := strings.NewReplacer("{{run_id}}", url.PathEscape(runID), "{{logical_operation}}", url.PathEscape(logicalOperation))

	var body io.Reader
	if len(c.p.Body) > 0 {
		b, err := fillJSON(c.p.Body, plain)
		if err != nil {
			return fmt.Errorf("workload: build body: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, c.p.Method, escaped.Replace(c.p.URL), body)
	if err != nil {
		return fmt.Errorf("workload: build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, v := range c.p.Headers {
		req.Header.Set(name, plain.Replace(v))
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("workload: %s %s: %w", c.p.Method, req.URL.Path, err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	failAt := c.p.FailureStatus
	if failAt == 0 {
		failAt = 500
	}
	if resp.StatusCode >= failAt {
		return fmt.Errorf("workload: %s %s returned %d", c.p.Method, req.URL.Path, resp.StatusCode)
	}
	return nil
}

// fillJSON replaces placeholders in every string of a JSON document (keys included)
// and re-encodes it, so a run id can never break the document's structure.
func fillJSON(raw json.RawMessage, r *strings.Replacer) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	return json.Marshal(fillValue(doc, r))
}

func fillValue(v any, r *strings.Replacer) any {
	switch t := v.(type) {
	case string:
		return r.Replace(t)
	case []any:
		for i := range t {
			t[i] = fillValue(t[i], r)
		}
		return t
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[r.Replace(k)] = fillValue(val, r)
		}
		return out
	default:
		return v
	}
}
