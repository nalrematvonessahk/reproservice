package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reproservice/internal/oracle"
)

// FR06: a scenario naming an invariant the stand's oracle catalog does not register is
// refused at import (422), before anything is stored or run. The store is nil on
// purpose: reaching it would panic, proving the request stops before persistence.
func TestCreateScenario_UnknownInvariantRejectedBeforeStore(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "config", "scenario.example.json"))
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(b), `"payment_exactly_once"`, `"stock_not_negative"`, 1)
	api := NewAPI(nil, nil, StandEnvironment{}, oracle.DefaultCatalog(), nil)

	rec := httptest.NewRecorder()
	api.createScenario(rec, httptest.NewRequest(http.MethodPost, "/api/scenarios", strings.NewReader(body)))

	if rec.Code != 422 {
		t.Fatalf("status = %d, want 422; body %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "UNKNOWN_INVARIANT") || !strings.Contains(rec.Body.String(), "stock_not_negative") {
		t.Fatalf("body %s does not name the error and the invariant", rec.Body)
	}
}
