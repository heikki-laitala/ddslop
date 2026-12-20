package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/heikki-laitala/ddslop/internal/report"
	"github.com/heikki-laitala/ddslop/internal/testutil"
)

func TestCheckTopKeepsRankAndSummary(t *testing.T) {
	root := repo(t, map[string]string{"a.rs": users, "b.rs": orders, "c.rs": syncUsers, "d.rs": syncPeople})
	args := []string{"check", "--format", "json", "--min-nodes", "20", root}
	full, _ := runCode(t, 1, args...)
	top, _ := runCode(t, 1, append(args, "--top", "1")...)
	want, got := decodeJSON[report.Report](t, full), decodeJSON[report.Report](t, top)
	if len(want.Candidates) != 2 || len(got.Candidates) != 1 ||
		got.Candidates[0].Fingerprint != want.Candidates[0].Fingerprint || got.Summary.Candidates != 2 {
		t.Fatalf("top = %+v, want the first of two ranked candidates with total 2", got)
	}
	wantError(t, "--top", append(args, "--top", "-1")...)
}

func TestCheckPathWithDiffKeepsOutsideOccurrence(t *testing.T) {
	root := committedRepo(t, map[string]string{"app/a.rs": users, "app-other/c.rs": syncUsers})
	testutil.WriteFiles(t, root, map[string]string{"b.rs": orders, "d.rs": syncPeople})
	args := []string{"--min-nodes", "20", "--diff", "HEAD", "--path", "app", root}
	stdout, _ := runCode(t, 1, append([]string{"check", "--format", "json"}, args...)...)
	r := decodeJSON[report.Report](t, stdout)
	if len(r.Candidates) != 1 || r.Summary.Candidates != 1 {
		t.Fatalf("path candidates = %+v, want one touching app", r)
	}
	c := r.Candidates[0]
	if len(c.Occurrences) != 2 || c.Occurrences[0].File != "app/a.rs" ||
		c.Occurrences[0].Changed || c.Occurrences[1].File != "b.rs" || !c.Occurrences[1].Changed {
		t.Fatalf("occurrences = %+v, want app/a.rs and changed b.rs", c.Occurrences)
	}
	runCode(t, 0, "explain", c.ID, "--format", "json", "--min-nodes", "20", "--diff", "HEAD", "--path", filepath.Join(root, "app", "a.rs"), root)
	wantError(t, "--path", "check", "--path", "missing", root)
}

func TestCheckCompactShowsOneLinePerCandidate(t *testing.T) {
	root := repo(t, map[string]string{"a.rs": users, "b.rs": orders})
	args := []string{"check", "--min-nodes", "20", root}
	stdout, _ := runCode(t, 1, append(args, "--format", "json")...)
	c := decodeJSON[report.Report](t, stdout).Candidates[0]
	compact, _ := runCode(t, 1, append(args, "--format", "compact")...)
	for _, field := range []string{c.ID, c.Kind, "score=", "copies=2", "a.rs", "b.rs"} {
		if !strings.Contains(compact, field) {
			t.Errorf("compact output %q is missing %q", compact, field)
		}
	}
	if strings.Count(compact, "\n") != 1 {
		t.Errorf("compact output = %q, want one line", compact)
	}
}
