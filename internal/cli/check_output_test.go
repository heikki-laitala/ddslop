package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/heikki-laitala/ddslop/internal/report"
	"github.com/heikki-laitala/ddslop/internal/testutil"
)

func TestCheckTopPreservesRankAndTotals(t *testing.T) {
	root := repo(t, map[string]string{
		"a.rs": users, "b.rs": orders, "c.rs": syncUsers, "d.rs": syncPeople,
	})
	args := []string{"check", "--format", "json", "--min-nodes", "20", root}
	full, _ := runCode(t, 1, args...)
	limited, _ := runCode(t, 1, append(args, "--top", "1")...)
	want, got := decodeJSON[report.Report](t, full), decodeJSON[report.Report](t, limited)
	if len(want.Candidates) != 2 || len(got.Candidates) != 1 ||
		got.Candidates[0].Fingerprint != want.Candidates[0].Fingerprint ||
		got.Summary.Candidates != 2 || got.Summary.Health != want.Summary.Health {
		t.Fatalf("unexpected limited report: %s", limited)
	}
	runCode(t, 2, append(args, "--top", "-1")...)
}

func TestCheckPathKeepsCopiesAcrossDirectories(t *testing.T) {
	root := committedRepo(t, map[string]string{
		"app/a.rs": users, "app-old/c.rs": syncUsers,
	})
	testutil.WriteFiles(t, root, map[string]string{"other/b.rs": orders, "app-old/d.rs": syncPeople})
	args := []string{"--min-nodes", "20", "--diff", "HEAD", "--path", "app", "--top", "1", root}
	r := oneCandidate[jsonReport](t, args...)
	c := r.Candidates[0]
	if r.Summary.Candidates != 1 || len(c.Occurrences) != 2 ||
		filepath.ToSlash(c.Occurrences[0].File) != "app/a.rs" || c.Occurrences[0].Changed ||
		filepath.ToSlash(c.Occurrences[1].File) != "other/b.rs" || !c.Occurrences[1].Changed {
		t.Fatalf("unexpected path-filtered report: %+v", r)
	}
	runCode(t, 0, "explain", "--min-nodes", "20", "--diff", "HEAD", c.ID, root)
	runCode(t, 0, "check", "--path", "missing", "--min-nodes", "20", root)
}

func TestCheckCompactListsCandidatesOnOneLine(t *testing.T) {
	root := repo(t, map[string]string{"a.rs": users, "b.rs": orders})
	r := oneCandidate[jsonReport](t, "--min-nodes", "20", root)
	c := r.Candidates[0]
	stdout, _ := runCode(t, 1, "check", "--format", "compact", "--min-nodes", "20", root)
	line, rest, _ := strings.Cut(stdout, "\n")
	want := fmt.Sprintf("%s %s score=%d copies=2 files=\"a.rs\", \"b.rs\"", c.ID, c.Kind, c.Score.DuplicatedNodes)
	if line != want || !strings.HasPrefix(rest, "1 candidate(s)") {
		t.Fatalf("unexpected compact report: %s", stdout)
	}
}
