package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckPathFilterLimitsCandidatesToMatchingFiles(t *testing.T) {
	root := repo(t, map[string]string{
		"src/a.rs":   users,
		"src/b.rs":   orders,
		"other/c.rs": users,
	})

	stdout, _ := runCode(t, 1, "check", "--format", "json", "--min-nodes", "20", "--path", filepath.Join("src"), root)
	r := decode(t, stdout)
	if r.Summary.Candidates != 1 || len(r.Candidates) != 1 {
		t.Fatalf("path-filtered candidates = %d/%d, want 1/1", r.Summary.Candidates, len(r.Candidates))
	}
	for _, c := range r.Candidates {
		for _, o := range c.Occurrences {
			if !strings.HasPrefix(filepath.ToSlash(o.File), "src/") {
				t.Fatalf("occurrence outside path filter: %+v", o)
			}
		}
	}
}

func TestCheckTopTruncatesReportedCandidates(t *testing.T) {
	root := repo(t, map[string]string{
		"a.rs": users,
		"b.rs": orders,
		"c.rs": strings.ReplaceAll(users, "load_user", "load_person"),
	})

	stdout, _ := runCode(t, 1, "check", "--format", "json", "--min-nodes", "20", "--top", "1", root)
	r := decode(t, stdout)
	if r.Summary.Candidates != 2 {
		t.Fatalf("summary candidates = %d, want 2", r.Summary.Candidates)
	}
	if len(r.Candidates) != 1 {
		t.Fatalf("top candidates = %d, want 1", len(r.Candidates))
	}
}
