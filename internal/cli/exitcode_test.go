package cli

import (
	"testing"

	"reproservice/internal/schema"
)

// TC-FR14: the documented contract, exactly. Changing a code is a breaking change for
// every CI job that uses reprocli and must update internal/cli/README.md as well.
func TestExitCodes_MatchDocumentedContract(t *testing.T) {
	want := map[Result]int{
		"PASS": 0, "VIOLATION": 10, "OTHER_FAILURE": 11, "TIMEOUT": 12, "INAPPLICABLE": 13,
		"CANCELLED": 14, "INFRA_ERROR": 20, "CONTROLLER_ERROR": 21, "WAIT_TIMEOUT": 22,
		"USAGE_ERROR": 64, "INVALID_SCENARIO": 65, "INTERRUPTED": 130,
	}
	if len(exitCodes) != len(want) {
		t.Fatalf("exitCodes has %d entries, contract has %d", len(exitCodes), len(want))
	}
	seen := map[int]Result{}
	for r, code := range want {
		if got, ok := exitCodes[r]; !ok || got != code {
			t.Errorf("%s: got %d (present=%v), want %d", r, got, ok, code)
		}
		if other, dup := seen[code]; dup {
			t.Errorf("code %d used by both %s and %s", code, r, other)
		}
		seen[code] = r
	}
	for _, reserved := range []int{1, 2} {
		if r, used := seen[reserved]; used {
			t.Errorf("exit code %d must stay unused (go run / Go panic), but %s uses it", reserved, r)
		}
	}
	if got := exitCodeOf("SOMETHING_NEW"); got != exitControllerError {
		t.Errorf("unmapped result must fail closed to %d, got %d", exitControllerError, got)
	}
}

// Every state x outcome pair, including empty and unknown values on both axes.
func TestClassifyRun_ExhaustiveStateOutcomeTable(t *testing.T) {
	states := []schema.RunState{
		schema.StateValidating, schema.StateResetting, schema.StateReady, schema.StateRunning,
		schema.StateAsserting, schema.StateCompleted, schema.StateCancelled, schema.StateInfraError,
		"", "EXPLODED", "completed",
	}
	outcomes := []schema.Outcome{
		schema.OutcomePass, schema.OutcomeOriginalFailure, schema.OutcomeOtherFailure,
		schema.OutcomeTimeout, schema.OutcomeInapplicable, "", "MAYBE", "pass",
	}
	type pair struct {
		s schema.RunState
		o schema.Outcome
	}
	verdicts := map[pair]Result{
		{schema.StateCompleted, schema.OutcomePass}:            ResultPass,
		{schema.StateCompleted, schema.OutcomeOriginalFailure}: ResultViolation,
		{schema.StateCompleted, schema.OutcomeOtherFailure}:    ResultOtherFailure,
		{schema.StateCompleted, schema.OutcomeTimeout}:         ResultTimeout,
		{schema.StateCompleted, schema.OutcomeInapplicable}:    ResultInapplicable,
		{schema.StateCancelled, ""}:                            ResultCancelled,
		{schema.StateInfraError, ""}:                           ResultInfraError,
	}
	working := map[schema.RunState]bool{
		schema.StateValidating: true, schema.StateResetting: true, schema.StateReady: true,
		schema.StateRunning: true, schema.StateAsserting: true,
	}
	for _, s := range states {
		for _, o := range outcomes {
			res, terminal, err := classifyRun(s, o)
			want, isVerdict := verdicts[pair{s, o}]
			switch {
			case isVerdict:
				if err != nil || !terminal || res != want {
					t.Errorf("(%q,%q): got (%q,%v,%v), want (%q,true,nil)", s, o, res, terminal, err, want)
				}
			case working[s] && o == "":
				if err != nil || terminal || res != "" {
					t.Errorf("(%q,%q): got (%q,%v,%v), want non-terminal", s, o, res, terminal, err)
				}
			default:
				if err == nil {
					t.Errorf("(%q,%q): got (%q,%v,nil), want an error (fail closed)", s, o, res, terminal)
				}
			}
			if res == ResultPass && !(s == schema.StateCompleted && o == schema.OutcomePass) {
				t.Errorf("(%q,%q) classified as PASS", s, o)
			}
		}
	}
}
