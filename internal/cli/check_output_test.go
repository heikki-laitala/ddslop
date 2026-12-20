package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/heikki-laitala/ddslop/internal/report"
	"github.com/heikki-laitala/ddslop/internal/testutil"
)

func TestCheckTopPreservesRankingAndSummary(t *testing.T) {
	root := repo(t, map[string]string{
		"app/users.rs": users, "other/orders.rs": orders,
		"application/one.rs": unrelated, "application/two.rs": unrelated,
	})
	full, _ := runCode(t, 1, "check", "--min-nodes", "1", root)
	all := decodeJSON[report.Report](t, full)
	if len(all.Candidates) < 2 || all.Candidates[0].Score.DuplicatedNodes <= all.Candidates[1].Score.DuplicatedNodes {
		t.Fatalf("want at least two differently ranked candidates: %s", full)
	}
	top, _ := runCode(t, 1, "check", "--min-nodes", "1", "--top", "1", root)
	got := decodeJSON[report.Report](t, top)
	if len(got.Candidates) != 1 || got.Candidates[0].Fingerprint != all.Candidates[0].Fingerprint ||
		got.Summary.Candidates != all.Summary.Candidates || got.Summary.Health != all.Summary.Health {
		t.Fatalf("top must keep the first candidate and full totals: %s", top)
	}
	wantError(t, "--top", "check", "--top", "-1", root)
}

func TestCheckPathKeepsCrossDirectoryCopies(t *testing.T) {
	root := repo(t, map[string]string{
		"app/users.rs": users, "other/orders.rs": orders,
		"application/one.rs": unrelated, "application/two.rs": unrelated,
	})
	r := oneCandidate[jsonReport](t, "--min-nodes", "1", "--path", "./app/", root)
	want := "rust renamed-clone [app/users.rs load_user, other/orders.rs load_order]"
	if got := strings.Join(candidateLines(r), "\n"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	runCode(t, 0, "check", "--path", "missing", root)
	explained, _ := runCode(t, 0, "explain", "--min-nodes", "1", "--path", "app/users.rs", r.Candidates[0].ID, root)
	wantContains(t, explained, r.Candidates[0].Fingerprint)
}

func TestCheckPathCombinesWithDiffBeforeTop(t *testing.T) {
	root := committedRepo(t, map[string]string{"app/users.rs": users, "application/one.rs": unrelated})
	testutil.WriteFiles(t, root, map[string]string{"other/orders.rs": orders, "application/two.rs": unrelated})

	r := oneCandidate[jsonReport](t, "--min-nodes", "1", "--diff", "HEAD", "--path", "application", "--top", "1", root)
	if r.Candidates[0].Kind != "exact-clone" || !r.Candidates[0].Occurrences[1].Changed {
		t.Fatalf("want changed exact clone under application, got %+v", r.Candidates[0])
	}
	runCode(t, 0, "check", "--min-nodes", "1", "--diff", "HEAD", "--path", "app", root)
}

func TestCheckCompactListsOneLineWithDistinctFiles(t *testing.T) {
	root := repo(t, map[string]string{
		"a.rs": users + strings.Replace(users, "load_user", "find_user", 1),
		"b.rs": orders,
	})
	r := oneCandidate[jsonReport](t, "--min-nodes", "20", root)
	c := r.Candidates[0]
	output, _ := runCode(t, 1, "check", "--min-nodes", "20", "--format", "compact", root)
	want := fmt.Sprintf("%s %s score=%d copies=3 files=\"a.rs\", \"b.rs\"\n", c.ID, c.Kind, c.Score.DuplicatedNodes)
	if output != want {
		t.Errorf("compact output = %q, want %q", output, want)
	}
}
