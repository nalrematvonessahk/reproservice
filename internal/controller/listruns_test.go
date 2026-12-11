package controller

import (
	"net/url"
	"testing"

	"reproservice/internal/controller/store"
)

func TestParseRunFilter(t *testing.T) {
	for _, tc := range []struct {
		query     string
		want      store.RunFilter
		wantField string
	}{
		{"", store.RunFilter{Limit: defaultListRuns}, ""},
		{"limit=1&after=run-9&scenario_id=s&reduction_id=red", store.RunFilter{Limit: 1, After: "run-9", ScenarioID: "s", ReductionID: "red"}, ""},
		{"limit=200", store.RunFilter{Limit: 200}, ""},
		{"limit=0", store.RunFilter{}, "limit"},
		{"limit=201", store.RunFilter{}, "limit"},
		{"limit=ten", store.RunFilter{}, "limit"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			q, _ := url.ParseQuery(tc.query)
			got, field, msg := parseRunFilter(q)
			if field != tc.wantField {
				t.Fatalf("field = %q (%s), want %q", field, msg, tc.wantField)
			}
			if field == "" && got != tc.want {
				t.Fatalf("filter = %+v, want %+v", got, tc.want)
			}
		})
	}
}
