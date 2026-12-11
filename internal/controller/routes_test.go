package controller

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestAPIRoutes_ExactAllowList pins NFR01's "произвольный compose/SQL из интерфейса не
// исполняется": the API exposes exactly these endpoints and nothing that runs compose,
// SQL or shell commands. Adding an endpoint means updating this list on purpose.
func TestAPIRoutes_ExactAllowList(t *testing.T) {
	want := []string{
		"GET /api/reductions/{id}",
		"GET /api/runs",
		"GET /api/runs/{id}",
		"GET /api/runs/{id}/events",
		"GET /api/runs/{id}/export",
		"GET /api/versions/{id}",
		"POST /api/runs",
		"POST /api/runs/{id}/cancel",
		"POST /api/runs/{id}/reduce",
		"POST /api/scenarios",
	}
	var got []string
	for _, r := range apiRoutes {
		got = append(got, r.Pattern)
		for _, banned := range []string{"compose", "exec", "sql", "shell"} {
			if strings.Contains(strings.ToLower(r.Pattern), banned) {
				t.Errorf("route %q looks like it executes %s", r.Pattern, banned)
			}
		}
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("routes = %v\nwant     %v", got, want)
	}
}
