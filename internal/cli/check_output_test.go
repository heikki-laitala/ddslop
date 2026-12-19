package cli

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCheckOutputSelection(t *testing.T) {
	root := repo(t, map[string]string{
		"app/users.rs":     users,
		"shared/orders.rs": orders,
		"apps/ledger.rs":   verifierLedger,
		"shared/types.rs":  verifierInsights,
	})
	args := []string{"check", "--format", "json", "--min-nodes", "20", root}
	runCode(t, 1, args...) // warm the index so both summaries reuse the same files
	full, _ := runCode(t, 1, args...)
	all := decode(t, full)
	if all.count() != 2 || all.Candidates[0].Kind != "renamed-clone" {
		t.Fatalf("fixture should produce two candidates with the function clone first: %s", full)
	}

	t.Run("top", func(t *testing.T) {
		out, _ := runCode(t, 1, append(args, "--top", "1")...)
		got := decode(t, out)
		if got.count() != 1 || got.Candidates[0].Fingerprint != all.Candidates[0].Fingerprint || got.Summary != all.Summary {
			t.Fatalf("expected the highest-ranked candidate and the full summary: %s", out)
		}
		wantError(t, "--top", append(args, "--top", "-1")...)
	})

	t.Run("path", func(t *testing.T) {
		out, _ := runCode(t, 1, append(args, "--path", "./app/", "--top", "1")...)
		got := decode(t, out)
		if got.count() != 1 || got.Summary.Candidates != 1 || len(got.Candidates[0].Occurrences) != 2 || got.Candidates[0].Fingerprint != all.Candidates[0].Fingerprint {
			t.Fatalf("expected just the clone touching app, with both occurrences: %s", out)
		}
		runCode(t, 0, append(args, "--path", "missing")...)
		out, _ = runCode(t, 1, append(args, "--path", filepath.Join("apps", "ledger.rs"))...)
		got = decode(t, out)
		if got.count() != 1 || got.Candidates[0].Kind != "duplicate-type" {
			t.Fatalf("expected only the duplicate type: %s", out)
		}
		out, _ = runCode(t, 0, "explain", "--format", "json", "--min-nodes", "20", "--path", "apps", "c1", root)
		wantContains(t, out, got.Candidates[0].Fingerprint)
	})

	t.Run("compact", func(t *testing.T) {
		out, _ := runCode(t, 1, append(args, "--format", "compact", "--top", "1")...)
		wantContains(t, out, "c1 renamed-clone", "score=", "copies=2", strconv.Quote(filepath.Join("app", "users.rs")), strconv.Quote(filepath.Join("shared", "orders.rs")))
		if strings.Count(out, "\n") != 1 {
			t.Fatalf("expected one compact line: %q", out)
		}
	})
}
