package controller

import (
	"reflect"
	"testing"

	"reproservice/internal/schema"
)

func testStand() StandEnvironment {
	return StandEnvironment{
		ComposeProfile:    "orders-demo",
		SeedHash:          "aaa111",
		ImageDigests:      map[string]string{"orders": "sha256:o1", "payments": "sha256:p1"},
		CheckoutTimeoutMs: 15000,
	}
}

func fields(ms []EnvMismatch) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Field)
	}
	return out
}

func TestPinEnvironment(t *testing.T) {
	noDigests := testStand()
	noDigests.ImageDigests = nil

	cases := []struct {
		name       string
		env        schema.Environment
		stand      StandEnvironment
		wantFields []string
		check      func(t *testing.T, got schema.Environment)
	}{
		{
			name:  "placeholder seed is filled from the stand",
			env:   schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001", SeedHash: schema.SeedHashPlaceholder},
			stand: testStand(),
			check: func(t *testing.T, got schema.Environment) {
				if got.SeedHash != "aaa111" {
					t.Errorf("seed_hash = %q, want aaa111", got.SeedHash)
				}
			},
		},
		{
			name:  "empty seed is filled too",
			env:   schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001"},
			stand: testStand(),
			check: func(t *testing.T, got schema.Environment) {
				if got.SeedHash != "aaa111" {
					t.Errorf("seed_hash = %q, want aaa111", got.SeedHash)
				}
			},
		},
		{
			name:  "explicit equal seed is accepted",
			env:   schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001", SeedHash: "aaa111"},
			stand: testStand(),
		},
		{
			name:       "explicit different seed is a mismatch",
			env:        schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001", SeedHash: "bbb222"},
			stand:      testStand(),
			wantFields: []string{"seed_hash"},
		},
		{
			name:       "profile differs",
			env:        schema.Environment{ComposeProfile: "other", SeedID: "seed-001"},
			stand:      testStand(),
			wantFields: []string{"compose_profile"},
		},
		{
			name:  "timeout 0 is filled with the stand timeout",
			env:   schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001"},
			stand: testStand(),
			check: func(t *testing.T, got schema.Environment) {
				if got.CheckoutTimeoutMs != 15000 {
					t.Errorf("checkout_timeout_ms = %d, want 15000", got.CheckoutTimeoutMs)
				}
			},
		},
		{
			name:       "explicit different timeout is a mismatch",
			env:        schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001", CheckoutTimeoutMs: 3000},
			stand:      testStand(),
			wantFields: []string{"checkout_timeout_ms"},
		},
		{
			name:  "stand digests unknown: scenario digests kept, not compared",
			env:   schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001", ImageDigests: map[string]string{"payments": "sha256:zzz"}},
			stand: noDigests,
			check: func(t *testing.T, got schema.Environment) {
				if !reflect.DeepEqual(got.ImageDigests, map[string]string{"payments": "sha256:zzz"}) {
					t.Errorf("image_digests = %v, want unchanged", got.ImageDigests)
				}
			},
		},
		{
			name:  "scenario digests empty: filled from the stand",
			env:   schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001", ImageDigests: map[string]string{}},
			stand: testStand(),
			check: func(t *testing.T, got schema.Environment) {
				if !reflect.DeepEqual(got.ImageDigests, testStand().ImageDigests) {
					t.Errorf("image_digests = %v, want stand digests", got.ImageDigests)
				}
			},
		},
		{
			name:       "digest differs for payments",
			env:        schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001", ImageDigests: map[string]string{"payments": "sha256:OLD"}},
			stand:      testStand(),
			wantFields: []string{"image_digests.payments"},
		},
		{
			name:       "service missing on the stand",
			env:        schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001", ImageDigests: map[string]string{"ghost": "sha256:g"}},
			stand:      testStand(),
			wantFields: []string{"image_digests.ghost"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ms := pinEnvironment(tc.env, tc.stand)
			if !reflect.DeepEqual(fields(ms), tc.wantFields) {
				t.Fatalf("mismatch fields = %v, want %v (%+v)", fields(ms), tc.wantFields, ms)
			}
			if tc.check != nil {
				tc.check(t, got)
			}
		})
	}
}

func TestPinEnvironment_MissingServiceReportsEmptyActual(t *testing.T) {
	_, ms := pinEnvironment(schema.Environment{ComposeProfile: "orders-demo", SeedID: "s", ImageDigests: map[string]string{"ghost": "sha256:g"}}, testStand())
	if len(ms) != 1 || ms[0].Pinned != "sha256:g" || ms[0].Actual != "" {
		t.Fatalf("got %+v, want one mismatch pinned sha256:g actual \"\"", ms)
	}
}

func TestCompareEnvironment_PinnedVersionAgainstChangedStand(t *testing.T) {
	pinned, ms := pinEnvironment(schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001", SeedHash: schema.SeedHashPlaceholder}, testStand())
	if len(ms) != 0 {
		t.Fatalf("pin: unexpected mismatches %+v", ms)
	}
	if got := compareEnvironment(pinned, testStand()); len(got) != 0 {
		t.Fatalf("same stand: unexpected mismatches %+v", got)
	}

	changed := testStand()
	changed.SeedHash = "ccc333"
	got := compareEnvironment(pinned, changed)
	want := []EnvMismatch{{Field: "seed_hash", Pinned: "aaa111", Actual: "ccc333"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestRepinEnvironment_TakesStandValuesKeepsSeedID(t *testing.T) {
	env := schema.Environment{ComposeProfile: "other", SeedID: "seed-001", SeedHash: "bbb222", CheckoutTimeoutMs: 3000, ImageDigests: map[string]string{"payments": "sha256:OLD"}}
	got := repinEnvironment(env, testStand())
	want := schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001", SeedHash: "aaa111", CheckoutTimeoutMs: 15000, ImageDigests: testStand().ImageDigests}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if ms := compareEnvironment(got, testStand()); len(ms) != 0 {
		t.Fatalf("repinned env still mismatches: %+v", ms)
	}
}

func TestStandFromEnv(t *testing.T) {
	env := map[string]string{"STAND_IMAGE_DIGESTS": `{"payments":"sha256:p1"}`}
	got, err := standFromEnv("aaa111", func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	want := StandEnvironment{ComposeProfile: "orders-demo", SeedHash: "aaa111", ImageDigests: map[string]string{"payments": "sha256:p1"}, CheckoutTimeoutMs: 15000}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	env = map[string]string{"STAND_PROFILE": "other"}
	got, err = standFromEnv("aaa111", func(k string) string { return env[k] })
	if err != nil || got.ComposeProfile != "other" || len(got.ImageDigests) != 0 {
		t.Fatalf("got %+v, %v; want profile other and no digests", got, err)
	}

	env = map[string]string{"STAND_IMAGE_DIGESTS": `not json`}
	if _, err := standFromEnv("aaa111", func(k string) string { return env[k] }); err == nil {
		t.Fatal("invalid STAND_IMAGE_DIGESTS must be an error")
	}
}
