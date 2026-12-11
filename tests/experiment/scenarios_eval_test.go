package main

import (
	"os"
	"testing"

	"reproservice/internal/oracle"
)

// The six evaluation scenarios of tests/EVALUATION.md (S1 is the NFR03 scenario). This
// test pins their shape so an edit that changes what the campaign measures fails here:
// each file must be admitted in official mode against the repository seed, name an
// invariant the shipped oracle catalog registers, and keep its intervention set.
func TestEvaluationScenarios_ShapeAndAdmission(t *testing.T) {
	seed, err := os.ReadFile("../../deploy/sql/seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		file      string
		invariant string
		count     int
		chained   int // interventions with an explicit depends_on
	}{
		{"scenarios/s1-lost-payment-response.json", "payment_exactly_once", 1, 0},
		{"scenarios/s2-repeated-reservation-after-timeout.json", "reservation_exactly_once", 3, 0},
		{"scenarios/s3-inventory-error-after-payment.json", "paid_order_is_reserved", 3, 0},
		{"scenarios/s4-delay-longer-than-retry-timeout.json", "payment_exactly_once", 3, 0},
		{"scenarios/s5-two-independent-failures.json", "order_effects_exactly_once", 4, 0},
		{"scenarios/s6-dependent-chain-of-three.json", "paid_order_is_reserved", 3, 2},
	}
	catalog := oracle.DefaultCatalog()
	for _, w := range want {
		t.Run(w.file, func(t *testing.T) {
			scs, err := loadScenarios([]string{w.file})
			if err != nil {
				t.Fatal(err)
			}
			p := scs[0].Parsed
			if st, err := checkScenarioAdmission(ModeOfficial, scs[0], sha256Hex(seed)); err != nil || st != SeedVerified {
				t.Fatalf("admission %s %v", st, err)
			}
			if !catalog.Known(p.InvariantID) || p.InvariantID != w.invariant {
				t.Errorf("invariant %q, want %q registered in the default catalog", p.InvariantID, w.invariant)
			}
			if len(p.Interventions) != w.count {
				t.Errorf("%d interventions, want %d", len(p.Interventions), w.count)
			}
			chained := 0
			for _, iv := range p.Interventions {
				if len(iv.DependsOn) > 0 {
					chained++
				}
			}
			if chained != w.chained {
				t.Errorf("%d interventions with depends_on, want %d", chained, w.chained)
			}
			if p.Environment.CheckoutTimeoutMs != 15000 || p.Budget.Runs != 100 || p.Budget.Seconds != 600 {
				t.Errorf("environment/budget differ from the shared evaluation conditions: %+v %+v", p.Environment, p.Budget)
			}
		})
	}
}
