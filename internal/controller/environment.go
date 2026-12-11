package controller

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"reproservice/internal/schema"
)

// StandEnvironment is what this controller's stand actually is (FR07): the compose
// profile it was started with, the hash of the seed file the runner loads, the image
// ids of the stand's services (empty when the stand was started without
// STAND_IMAGE_DIGESTS) and the business-operation timeout.
type StandEnvironment struct {
	ComposeProfile    string
	SeedHash          string
	ImageDigests      map[string]string
	CheckoutTimeoutMs int
}

// EnvMismatch is one difference between a scenario version's recorded environment
// and the stand. Field is "compose_profile", "seed_hash", "checkout_timeout_ms" or
// "image_digests.<service>".
type EnvMismatch struct {
	Field  string `json:"field"`
	Pinned string `json:"pinned"`
	Actual string `json:"actual"`
}

// pinEnvironment fills a freshly imported scenario's placeholder fields from the stand
// and reports every explicit value that differs from it. Placeholders: seed_hash ""
// or SeedHashPlaceholder, checkout_timeout_ms 0, image_digests empty (filled only when
// the stand's digests are known).
func pinEnvironment(env schema.Environment, stand StandEnvironment) (schema.Environment, []EnvMismatch) {
	if env.SeedHash == "" || env.SeedHash == schema.SeedHashPlaceholder {
		env.SeedHash = stand.SeedHash
	}
	if env.CheckoutTimeoutMs == 0 {
		env.CheckoutTimeoutMs = stand.CheckoutTimeoutMs
	}
	if len(env.ImageDigests) == 0 && len(stand.ImageDigests) > 0 {
		env.ImageDigests = copyDigests(stand.ImageDigests)
	}
	return env, compareEnvironment(env, stand)
}

// compareEnvironment applies the same equality rules as pinEnvironment without
// filling anything. Image digests are compared only when the stand's are known.
func compareEnvironment(pinned schema.Environment, stand StandEnvironment) []EnvMismatch {
	var ms []EnvMismatch
	if pinned.ComposeProfile != stand.ComposeProfile {
		ms = append(ms, EnvMismatch{Field: "compose_profile", Pinned: pinned.ComposeProfile, Actual: stand.ComposeProfile})
	}
	if pinned.SeedHash != stand.SeedHash {
		ms = append(ms, EnvMismatch{Field: "seed_hash", Pinned: pinned.SeedHash, Actual: stand.SeedHash})
	}
	if pinned.CheckoutTimeoutMs != 0 && pinned.CheckoutTimeoutMs != stand.CheckoutTimeoutMs {
		ms = append(ms, EnvMismatch{Field: "checkout_timeout_ms", Pinned: fmt.Sprint(pinned.CheckoutTimeoutMs), Actual: fmt.Sprint(stand.CheckoutTimeoutMs)})
	}
	if len(stand.ImageDigests) > 0 {
		services := make([]string, 0, len(pinned.ImageDigests))
		for svc := range pinned.ImageDigests {
			services = append(services, svc)
		}
		sort.Strings(services)
		for _, svc := range services {
			if actual := stand.ImageDigests[svc]; actual != pinned.ImageDigests[svc] {
				ms = append(ms, EnvMismatch{Field: "image_digests." + svc, Pinned: pinned.ImageDigests[svc], Actual: actual})
			}
		}
	}
	return ms
}

// repinEnvironment is the explicit "create a new version for this stand" path: every
// pinned field takes the stand's value; seed_id is the scenario's own label and stays.
func repinEnvironment(env schema.Environment, stand StandEnvironment) schema.Environment {
	env.ComposeProfile = stand.ComposeProfile
	env.SeedHash = stand.SeedHash
	env.CheckoutTimeoutMs = stand.CheckoutTimeoutMs
	if len(stand.ImageDigests) > 0 {
		env.ImageDigests = copyDigests(stand.ImageDigests)
	}
	return env
}

// describeMismatches renders mismatches for the error message.
func describeMismatches(ms []EnvMismatch) string {
	parts := make([]string, len(ms))
	for i, m := range ms {
		parts[i] = fmt.Sprintf("%s: scenario %q, stand %q", m.Field, m.Pinned, m.Actual)
	}
	return strings.Join(parts, "; ")
}

func copyDigests(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// standFromEnv describes this controller's stand from its environment variables:
// STAND_PROFILE (default "orders-demo") and STAND_IMAGE_DIGESTS (JSON object
// service -> image id, written by scripts/stand-up.sh; empty = digests unknown).
func standFromEnv(seedHash string, getenv func(string) string) (StandEnvironment, error) {
	st := StandEnvironment{
		ComposeProfile:    getenv("STAND_PROFILE"),
		SeedHash:          seedHash,
		CheckoutTimeoutMs: int(defaultCheckoutTimeout / time.Millisecond),
	}
	if st.ComposeProfile == "" {
		st.ComposeProfile = "orders-demo"
	}
	if raw := strings.TrimSpace(getenv("STAND_IMAGE_DIGESTS")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &st.ImageDigests); err != nil {
			return StandEnvironment{}, fmt.Errorf("STAND_IMAGE_DIGESTS must be a JSON object of service -> image id: %w", err)
		}
	}
	return st, nil
}
