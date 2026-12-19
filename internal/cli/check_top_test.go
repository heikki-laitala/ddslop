package cli

import (
	"path/filepath"
	"testing"
)

func TestCheckTopLimitsCandidatesButKeepsSummary(t *testing.T) {
	root := repo(t, map[string]string{
		"a.rs": users,
		"b.rs": orders,
		"c.rs": users,
	})

	stdout, _ := runCode(t, 1, "check", "--format", "json", "--min-nodes", "20", "--top", "1", root)
	r := decode(t, stdout)
	if len(r.Candidates) != 1 || r.Summary.Candidates != 1 {
		t.Fatalf("report = %+v, want one top candidate", r)
	}
	if got := filepath.ToSlash(r.Candidates[0].Occurrences[0].File); got != "a.rs" && got != "b.rs" && got != "c.rs" {
		t.Fatalf("top candidate file = %q", got)
	}
}

func TestCheckPathFiltersCandidates(t *testing.T) {
	root := repo(t, map[string]string{
		"src/users.rs":  users,
		"src/orders.rs": orders,
		"src/math.rs":   unrelated,
	})

	stdout, _ := runCode(t, 1, "check", "--format", "json", "--min-nodes", "20", "--path", "src/orders.rs", root)
	r := decode(t, stdout)
	if len(r.Candidates) != 1 || r.Summary.Candidates != 1 {
		t.Fatalf("report = %+v, want one filtered candidate", r)
	}
	for _, occ := range r.Candidates[0].Occurrences {
		if filepath.ToSlash(occ.File) != "src/orders.rs" {
			t.Fatalf("occurrence = %+v, want only src/orders.rs", occ)
		}
	}
}
