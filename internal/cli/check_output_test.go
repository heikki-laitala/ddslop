package cli

import (
	"strings"
	"testing"

	"github.com/heikki-laitala/ddslop/internal/report"
	"github.com/heikki-laitala/ddslop/internal/testutil"
)

func TestCheckTopKeepsHighestScoreAndFullSummary(t *testing.T) {
	root := repo(t, map[string]string{"a.rs": users, "b.rs": orders, "c.rs": syncUsers, "d.rs": syncPeople})
	args := []string{"check", "--format", "json", "--min-nodes", "20", root}
	full, _ := runCode(t, 1, args...)
	out, _ := runCode(t, 1, append(args, "--top", "1")...)
	all, top := decodeJSON[report.Report](t, full), decodeJSON[report.Report](t, out)
	if len(all.Candidates) != 2 || all.Candidates[0].Score.DuplicatedNodes <= all.Candidates[1].Score.DuplicatedNodes {
		t.Fatalf("fixture must give two candidates in descending score order: %v", all.Candidates)
	}
	if len(top.Candidates) != 1 || top.Candidates[0].Fingerprint != all.Candidates[0].Fingerprint ||
		top.Summary.Candidates != 2 || top.Summary.Health != all.Summary.Health {
		t.Errorf("unexpected top report: %+v", top)
	}
	for _, n := range []string{"0", "10"} {
		out, _ = runCode(t, 1, append(args, "--top", n)...)
		if got := len(decode(t, out).Candidates); got != 2 {
			t.Errorf("--top %s returned %d candidates, want 2", n, got)
		}
	}
	wantError(t, "--top", append(args, "--top", "-1")...)
}

func TestCheckPathComposesWithDiffAndRetainsOutsideCopies(t *testing.T) {
	root := committedRepo(t, map[string]string{"src/a.rs": users, "src-other/c.rs": syncUsers})
	testutil.WriteFiles(t, root, map[string]string{"outside/b.rs": orders, "src-other/d.rs": syncPeople})
	args := []string{"check", "--format", "json", "--min-nodes", "20", "--diff", "HEAD", root}
	out, _ := runCode(t, 1, append(args, "--path", "./src/", "--top", "1")...)
	r := decode(t, out)
	if len(r.Candidates) != 1 || r.Summary.Candidates != 1 || r.Summary.Files != 4 {
		t.Fatalf("unexpected scoped report: %s", out)
	}
	changed := map[string]bool{}
	for _, o := range r.Candidates[0].Occurrences {
		changed[o.File] = o.Changed
	}
	if inScope, ok := changed["src/a.rs"]; len(changed) != 2 || !ok || inScope || !changed["outside/b.rs"] {
		t.Errorf("unexpected occurrences or changed flags: %v", changed)
	}
	runCode(t, 1, append(args, "--path", "src/a.rs")...)
	runCode(t, 0, append(args, "--path", "missing")...)
	wantError(t, "--path", append(args, "--path", "../outside")...)
}

func TestCheckCompactPrintsOneLinePerCandidate(t *testing.T) {
	root := repo(t, map[string]string{"src/users.rs": users, "src/orders.rs": orders})
	out, _ := runCode(t, 1, "check", "--format", "compact", "--min-nodes", "20", root)
	if strings.Count(out, "\n") != 1 {
		t.Fatalf("expected one compact line, got %q", out)
	}
	wantContains(t, out, "c1 renamed-clone", "score=", "copies=2", `"src/orders.rs"`, `"src/users.rs"`)
}
