package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reproservice/internal/oracle"
	"reproservice/internal/schema"
)

type fakeRoutes struct {
	routes map[string]schema.Protocol
	err    error
}

func (f fakeRoutes) DescribeRoutes(context.Context) (map[string]schema.Protocol, error) {
	return f.routes, f.err
}

// ledgerScenario is config/ledger/double-debit.json with the action of its second
// intervention (grpc_error on GetBalance) replaced.
func ledgerScenario(t *testing.T, action string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "config", "ledger", "double-debit.json"))
	if err != nil {
		t.Fatal(err)
	}
	var sc map[string]any
	if err := json.Unmarshal(b, &sc); err != nil {
		t.Fatal(err)
	}
	var a map[string]any
	if err := json.Unmarshal([]byte(action), &a); err != nil {
		t.Fatal(err)
	}
	sc["interventions"].([]any)[1].(map[string]any)["action"] = a
	out, _ := json.Marshal(sc)
	return string(out)
}

// FR15: http_error on a gRPC target is refused at import with the field at fault. The
// store is nil: reaching it would panic, so a 422 proves nothing was stored.
func TestCreateScenario_ProtocolMismatchRejectedBeforeStore(t *testing.T) {
	catalog, err := oracle.LoadCatalog(filepath.Join("..", "..", "deploy", "ledger", "oracle-catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	api := NewAPI(nil, nil, StandEnvironment{}, catalog,
		fakeRoutes{routes: map[string]schema.Protocol{"ledger": schema.ProtocolGRPC}})
	rec := httptest.NewRecorder()
	body := ledgerScenario(t, `{"type":"http_error","status_code":503}`)
	api.createScenario(rec, httptest.NewRequest(http.MethodPost, "/api/scenarios", strings.NewReader(body)))
	if rec.Code != 422 {
		t.Fatalf("status = %d, want 422; body %s", rec.Code, rec.Body)
	}
	var e schema.APIError
	json.Unmarshal(rec.Body.Bytes(), &e)
	if e.Code != "PROTOCOL_MISMATCH" || e.Field != "interventions[1].action.type" || !strings.Contains(e.Message, "use grpc_error") {
		t.Fatalf("error = %+v", e)
	}
}

func TestAPI_CheckProtocols(t *testing.T) {
	sc := func(target string, a schema.ActionType) *schema.Scenario {
		return &schema.Scenario{Interventions: []schema.Intervention{{ID: "i", Selector: schema.Selector{Target: target}, Action: schema.Action{Type: a}}}}
	}
	grpcStand := fakeRoutes{routes: map[string]schema.Protocol{"ledger": schema.ProtocolGRPC, "payments": schema.ProtocolHTTP}}
	for _, tc := range []struct {
		name       string
		routes     routeSource
		sc         *schema.Scenario
		wantStatus string
		wantField  bool
	}{
		{"grpc_error on an HTTP target", grpcStand, sc("payments", schema.ActionGRPCError), protocolChecked, true},
		{"grpc_error on a gRPC target", grpcStand, sc("ledger", schema.ActionGRPCError), protocolChecked, false},
		{"unknown target is left to the run (INAPPLICABLE)", grpcStand, sc("nowhere", schema.ActionHTTPError), protocolChecked, false},
		{"proxy unavailable", fakeRoutes{err: errors.New("unavailable")}, sc("ledger", schema.ActionHTTPError), protocolSkipped, false},
		{"no proxy configured", nil, sc("ledger", schema.ActionHTTPError), protocolSkipped, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &API{routes: tc.routes}
			status, field, msg := a.checkProtocols(context.Background(), tc.sc)
			if status != tc.wantStatus || (field != "") != tc.wantField {
				t.Fatalf("status %q field %q (%s), want %q field %v", status, field, msg, tc.wantStatus, tc.wantField)
			}
		})
	}
}
