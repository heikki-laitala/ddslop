package cli

import (
	"fmt"
	"path/filepath"
	"testing"
)

func checkOutputRepo(t *testing.T) string {
	t.Helper()
	return repo(t, map[string]string{
		"src/app/users.rs":    users,
		"src/apple/orders.rs": orders,
		"src/app/limit.rs":    "pub const MAX_ENTRIES: usize = 64;\n",
		"src/shared/limit.rs": "pub const MAX_ENTRIES: usize = 64;\n",
	})
}

func TestCheckTopKeepsTotal(t *testing.T) {
	root := checkOutputRepo(t)
	r := oneCandidate[jsonReport](t, "--min-nodes", "20", "--top", "1", root)
	if r.Summary.Candidates != 2 || r.Candidates[0].Kind != "renamed-clone" {
		t.Fatalf("want highest-scoring clone and two total candidates, got %+v", r)
	}
	wantError(t, "--top", "check", "--top", "-1", root)
}

func TestCheckPathKeepsCopiesOutsidePath(t *testing.T) {
	root := checkOutputRepo(t)
	r := oneCandidate[jsonReport](t, "--min-nodes", "20", "--path", "./src/app/limit.rs", "--top", "1", root)
	c := r.Candidates[0]
	if r.Summary.Candidates != 1 || c.Kind != "duplicate-constant" || c.ID != "c2" || len(c.Occurrences) != 2 ||
		filepath.ToSlash(c.Occurrences[1].File) != "src/shared/limit.rs" {
		t.Fatalf("want the second candidate with both occurrences, got %+v", r)
	}
	runCode(t, 0, "check", "--min-nodes", "20", "--path", "src/ap", root)
}

func TestCheckCompactShowsOneLinePerCandidate(t *testing.T) {
	root := checkOutputRepo(t)
	r := oneCandidate[jsonReport](t, "--min-nodes", "20", "--path", "src/apple", root)
	out, _ := runCode(t, 1, "check", "--min-nodes", "20", "--format", "compact", "--path", "src/apple", root)
	want := fmt.Sprintf("c1 renamed-clone score=%d copies=2 files=[%q %q]\n",
		r.Candidates[0].Score.DuplicatedNodes, "src/app/users.rs", "src/apple/orders.rs")
	if out != want {
		t.Fatalf("compact output = %q, want %q", out, want)
	}
}
