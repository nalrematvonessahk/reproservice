package controller

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type captured struct {
	method, path, contentType string
	header                    http.Header
	body                      map[string]any
	rawBody                   string
}

func captureServer(t *testing.T, status int) (*httptest.Server, *captured) {
	t.Helper()
	c := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.method, c.path, c.contentType, c.header = r.Method, r.URL.EscapedPath(), r.Header.Get("Content-Type"), r.Header.Clone()
		b, _ := io.ReadAll(r.Body)
		c.rawBody = string(b)
		if len(b) > 0 {
			if err := json.Unmarshal(b, &c.body); err != nil {
				t.Errorf("body is not JSON: %v: %s", err, b)
			}
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

// The default profile must send exactly the request the hardcoded demo client sent
// before workload profiles existed, so every pinned scenario keeps its behaviour.
func TestDefaultWorkload_SendsTheDemoCheckout(t *testing.T) {
	srv, c := captureServer(t, 200)
	p, err := LoadWorkload("", DefaultWorkload(srv.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	if err := NewWorkloadClient(p).Execute(context.Background(), "run-7", "checkout-001"); err != nil {
		t.Fatal(err)
	}
	if c.method != "POST" || c.path != "/checkout" || c.contentType != "application/json" {
		t.Fatalf("request = %s %s (%s), want POST /checkout (application/json)", c.method, c.path, c.contentType)
	}
	want := map[string]any{"order_id": "run-7", "logical_operation": "checkout-001", "run_id": "run-7", "amount_cents": float64(1999), "sku": "sku-demo-1"}
	if !reflect.DeepEqual(c.body, want) {
		t.Fatalf("body = %v, want %v", c.body, want)
	}
}

// A second workload: another method, the run id in the path and a header, a nested body.
func TestWorkload_SecondProfile(t *testing.T) {
	srv, c := captureServer(t, 201)
	doc := `{"method":"PUT","url":"` + srv.URL + `/tickets/{{run_id}}",
		"headers":{"X-Trace":"op={{logical_operation}}","Authorization":"Bearer test"},
		"body":{"title":"repro","meta":{"run":"{{run_id}}","tags":["{{logical_operation}}",1,true,null]}}}`
	p, err := ParseWorkload([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	runID := `r 1/"x"`
	if err := NewWorkloadClient(p).Execute(context.Background(), runID, "open-ticket"); err != nil {
		t.Fatal(err)
	}
	if c.method != "PUT" || c.path != "/tickets/r%201%2F%22x%22" {
		t.Fatalf("request = %s %s, want PUT with the path-escaped run id", c.method, c.path)
	}
	if got := c.header.Get("X-Trace"); got != "op=open-ticket" {
		t.Fatalf("X-Trace = %q", got)
	}
	meta := c.body["meta"].(map[string]any)
	if meta["run"] != runID {
		t.Fatalf("meta.run = %v, want %q (a quote in the run id must not break the JSON)", meta["run"], runID)
	}
	if tags := meta["tags"].([]any); tags[0] != "open-ticket" || tags[1] != float64(1) || tags[2] != true || tags[3] != nil {
		t.Fatalf("tags = %v", tags)
	}
}

func TestWorkload_StatusAndBodyless(t *testing.T) {
	srv, c := captureServer(t, 409)
	p, err := ParseWorkload([]byte(`{"method":"GET","url":"` + srv.URL + `/start","failure_status":400}`))
	if err != nil {
		t.Fatal(err)
	}
	err = NewWorkloadClient(p).Execute(context.Background(), "r", "op")
	if err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("err = %v, want the 409 reported (failure_status 400)", err)
	}
	if c.rawBody != "" || c.contentType != "" {
		t.Fatalf("a profile without body must send none: body %q, content type %q", c.rawBody, c.contentType)
	}
	// With the default failure status a 4xx is not an operation failure (as before).
	srv2, _ := captureServer(t, 409)
	if err := NewWorkloadClient(DefaultWorkload(srv2.URL)).Execute(context.Background(), "r", "op"); err != nil {
		t.Fatalf("default failure status: 409 must not be an error, got %v", err)
	}
	srv3, _ := captureServer(t, 503)
	if err := NewWorkloadClient(DefaultWorkload(srv3.URL)).Execute(context.Background(), "r", "op"); err == nil {
		t.Fatal("default failure status: 503 must be an error")
	}
}

// A request that outlives the checkout window must be reported as a timeout (TIMEOUT
// outcome), not as an operation failure.
func TestWorkload_DeadlineIsTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := NewWorkloadClient(DefaultWorkload(srv.URL)).Execute(ctx, "r", "op")
	if err == nil || !isTimeout(err) {
		t.Fatalf("err = %v, want a timeout", err)
	}
}

func TestParseWorkload_RejectsBadInput(t *testing.T) {
	cases := []struct{ name, doc, want string }{
		{"not json", `{`, "parse"},
		{"unknown field", `{"method":"POST","url":"http://a/b","script":"x"}`, "unknown field"},
		{"lower-case method", `{"method":"post","url":"http://a/b"}`, "method"},
		{"relative url", `{"method":"POST","url":"/checkout"}`, "absolute"},
		{"file url", `{"method":"POST","url":"file:///etc/passwd"}`, "absolute"},
		{"unknown placeholder in url", `{"method":"POST","url":"http://a/{{order}}"}`, "unknown placeholder"},
		{"unknown placeholder in body", `{"method":"POST","url":"http://a/b","body":{"x":"{{env.SECRET}}"}}`, "unknown placeholder"},
		{"bad header name", `{"method":"POST","url":"http://a/b","headers":{"X Bad":"1"}}`, "header name"},
		{"header injection", `{"method":"POST","url":"http://a/b","headers":{"X-A":"1\r\nX-B: 2"}}`, "one line"},
		{"failure status", `{"method":"POST","url":"http://a/b","failure_status":99}`, "failure_status"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseWorkload([]byte(c.doc))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}
}

func TestLoadWorkload_File(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadWorkload(filepath.Join(dir, "missing.json"), DefaultWorkload("http://x")); err == nil {
		t.Fatal("a missing profile file must stop the controller, not fall back to the demo")
	}
	p := filepath.Join(dir, "w.json")
	os.WriteFile(p, []byte(`{"method":"POST","url":"http://sut:8080/run/{{run_id}}"}`), 0o600)
	got, err := LoadWorkload(p, DefaultWorkload("http://x"))
	if err != nil || got.URL != "http://sut:8080/run/{{run_id}}" {
		t.Fatalf("LoadWorkload = %+v, %v", got, err)
	}
	// The shipped example must stay valid and equal to the built-in demo workload.
	ex, err := LoadWorkload(filepath.Join("..", "..", "config", "workload-profile.example.json"), WorkloadProfile{})
	if err != nil {
		t.Fatalf("shipped example: %v", err)
	}
	def := DefaultWorkload("http://orders:8081")
	var a, b any
	json.Unmarshal(ex.Body, &a)
	json.Unmarshal(def.Body, &b)
	if ex.Method != def.Method || ex.URL != def.URL || !reflect.DeepEqual(a, b) {
		t.Fatalf("example %+v differs from the demo workload %+v", ex, def)
	}
}
