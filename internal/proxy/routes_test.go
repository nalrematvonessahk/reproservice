package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"reproservice/internal/schema"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadRoutes_NoDemoDefault(t *testing.T) {
	_, err := loadRoutes(env(nil))
	if err == nil || !strings.Contains(err.Error(), "no routes configured") {
		t.Fatalf("err = %v, want the proxy to refuse to start without routes", err)
	}
}

// The demo stand configures ROUTES exactly like this (deploy/docker-compose.yml).
func TestLoadRoutes_DemoStandRoutesUnchanged(t *testing.T) {
	routes, err := loadRoutes(env(map[string]string{"ROUTES": "payments=http://payments:8082,inventory=http://inventory:8083"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(routesKeys(routes), ","); got != "inventory,payments" {
		t.Fatalf("targets = %s", got)
	}
	if routes["payments"].String() != "http://payments:8082" || routes["inventory"].String() != "http://inventory:8083" {
		t.Fatalf("upstreams = %v, %v", routes["payments"], routes["inventory"])
	}
}

func TestLoadRoutes_FileProfile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "routes.json")
	os.WriteFile(p, []byte(`{"routes":[{"target":"tickets","upstream":"http://tickets:9100/api/"},{"target":"mailer","upstream":"https://mailer.internal"}]}`), 0o600)
	routes, err := loadRoutes(env(map[string]string{"ROUTES_FILE": p}))
	if err != nil {
		t.Fatal(err)
	}
	if routes["tickets"].String() != "http://tickets:9100/api" {
		t.Fatalf("tickets upstream = %s, want the trailing slash trimmed", routes["tickets"])
	}
	if routes["mailer"].String() != "https://mailer.internal" {
		t.Fatalf("mailer upstream = %s", routes["mailer"])
	}
	if _, err := loadRoutes(env(map[string]string{"ROUTES_FILE": p, "ROUTES": "a=http://a"})); err == nil {
		t.Fatal("ROUTES_FILE and ROUTES together must be refused")
	}
	if _, err := loadRoutes(env(map[string]string{"ROUTES_FILE": p + ".missing"})); err == nil {
		t.Fatal("a missing route profile must be refused")
	}
	// The shipped example parses and is the demo stand's routing.
	b, err := os.ReadFile(filepath.Join("..", "..", "config", "routes.example.json"))
	if err != nil {
		t.Fatal(err)
	}
	ex, err := parseRouteFile(b)
	if err != nil {
		t.Fatalf("shipped example: %v", err)
	}
	if ex["payments"].String() != "http://payments:8082" || ex["inventory"].String() != "http://inventory:8083" || len(ex) != 2 {
		t.Fatalf("example routes = %v", ex)
	}
}

func TestParseRoutes_RejectsBadInput(t *testing.T) {
	cases := []struct{ name, list, file, want string }{
		{name: "empty list", list: " , ", want: "no routes"},
		{name: "empty file", file: `{"routes":[]}`, want: "no routes"},
		{name: "unknown field", file: `{"routes":[{"target":"a","upstream":"http://a","weight":1}]}`, want: "unknown field"},
		{name: "upper-case target", list: "Payments=http://p", want: "target"},
		{name: "slash in target", list: "pay/ments=http://p", want: "target"},
		{name: "reserved target", list: "admin=http://p", want: "reserved"},
		{name: "duplicate", list: "a=http://p,a=http://q", want: "duplicate"},
		{name: "no scheme", list: "a=payments:8082", want: "absolute"},
		{name: "relative", list: "a=/payments", want: "absolute"},
		{name: "file scheme", file: `{"routes":[{"target":"a","upstream":"file:///etc"}]}`, want: "absolute"},
		{name: "query", list: "a=http://p/?x=1", want: "query"},
		{name: "credentials", list: "a=http://u:pw@p", want: "credentials"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var err error
			if c.file != "" {
				_, err = parseRouteFile([]byte(c.file))
			} else {
				_, err = parseRoutes(c.list)
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}
}

// A second route profile end to end through the real handler: a target other than
// the demo ones, an upstream with a base path, both the plain forwarding path and the
// fault path (drop after success), and an unknown target.
func TestProxy_SecondRouteProfile(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		io.Copy(io.Discard, r.Body)
		w.WriteHeader(201)
	}))
	defer up.Close()

	h := newHarness(t, http.NotFoundHandler())
	routes, err := parseRouteFile([]byte(`{"routes":[{"target":"tickets","upstream":"` + up.URL + `/api/v2/"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	h.s.routes = routes

	sel := schema.Selector{LogicalOperation: "checkout-001", Source: "orders", Target: "tickets", Method: "POST", NormalizedPath: "/open", Attempt: 1}
	h.activate(t, schema.Intervention{ID: "f1", Selector: sel, Action: schema.Action{Type: schema.ActionDropResponseAfterSuccess}})

	// Not matched by the intervention: plain forwarding.
	resp, err := h.do(t, "POST", "/tickets/comment", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("forwarded status = %d, want 201", resp.StatusCode)
	}
	// Matched: the upstream call completes, then the response is dropped.
	if resp, err := h.do(t, "POST", "/tickets/open", nil); err == nil {
		resp.Body.Close()
		t.Fatalf("matched request: got status %d, want the response dropped", resp.StatusCode)
	}
	// Unknown target: never forwarded.
	resp, err = h.do(t, "POST", "/payments/charge", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("unknown target status = %d, want 404", resp.StatusCode)
	}

	mu.Lock()
	got := strings.Join(paths, ",")
	mu.Unlock()
	if got != "/api/v2/comment,/api/v2/open" {
		t.Fatalf("upstream saw %s, want the base path joined once on both paths", got)
	}
	var fired bool
	for _, ev := range h.waitEvents(t, 2) {
		if ev.Target == "tickets" && ev.NormalizedPath == "/open" && ev.ActionID == "f1" {
			fired = true
		}
	}
	if !fired {
		t.Fatalf("no event for the dropped tickets request: %+v", h.events())
	}
}
