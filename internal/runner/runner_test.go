package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests cover the seed-identity half of FR02/FR07 without PostgreSQL. A Runner
// built with a nil pool panics on the first database call (pool.Begin), so a Reset that
// returns an error instead of panicking has provably stopped before touching the DB.

func writeSeed(t *testing.T, content []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "seed.sql")
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func newNoDB(t *testing.T, seedPath string) *Runner {
	t.Helper()
	r, err := New(nil, seedPath, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return r
}

func TestSeedHash_IsSHA256OfExactFileBytes(t *testing.T) {
	// Trailing whitespace and a comment-only body on purpose: the hash identifies the
	// file bytes, not the SQL they would execute or the database state they produce.
	content := []byte("-- comment only\n-- no statements \n")
	r := newNoDB(t, writeSeed(t, content))
	sum := sha256.Sum256(content)
	if got, want := r.SeedHash(), hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("SeedHash = %s, want sha256 of file bytes %s", got, want)
	}

	// A byte-level change that executes identically still yields a different identity.
	other := newNoDB(t, writeSeed(t, []byte("-- comment only\n-- no statements\n")))
	if other.SeedHash() == r.SeedHash() {
		t.Fatal("seed files differing only in whitespace must not share a hash")
	}
}

func TestSeedHash_ShippedSeedMatchesFileBytes(t *testing.T) {
	path := filepath.Join("..", "..", "deploy", "sql", "seed.sql")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read shipped seed: %v", err)
	}
	sum := sha256.Sum256(b)
	if got, want := newNoDB(t, path).SeedHash(), hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("SeedHash = %s, want %s", got, want)
	}
}

func TestNew_MissingSeedFileFails(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent.sql")
	r, err := New(nil, missing, nil)
	if err == nil {
		t.Fatalf("New succeeded with a missing seed file: %+v", r)
	}
	if r != nil {
		t.Fatalf("New returned a runner alongside an error: %+v", r)
	}
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "read seed file") {
		t.Fatalf("want a wrapped not-exist error from reading the seed file, got %v", err)
	}
}

func TestReset_SeedModifiedAfterStartup_FailsBeforeDB(t *testing.T) {
	path := writeSeed(t, []byte("-- baseline\n"))
	r := newNoDB(t, path)
	if err := os.WriteFile(path, []byte("-- baseline\nINSERT INTO orders VALUES ('x','y');\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := r.Reset(context.Background(), "run-1") // nil pool: reaching the DB would panic
	if err == nil {
		t.Fatal("Reset accepted a seed file that changed after startup")
	}
	if !strings.Contains(err.Error(), "seed file changed since startup") {
		t.Fatalf("want the seed-changed refusal, got %v", err)
	}
}

func TestReset_SeedRemovedAfterStartup_FailsBeforeDB(t *testing.T) {
	path := writeSeed(t, []byte("-- baseline\n"))
	r := newNoDB(t, path)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	err := r.Reset(context.Background(), "run-1") // nil pool: reaching the DB would panic
	if err == nil {
		t.Fatal("Reset succeeded although the seed file is gone")
	}
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "re-read seed file") {
		t.Fatalf("want a wrapped not-exist error from re-reading the seed file, got %v", err)
	}
}
