package cli

import "testing"

func TestCheckExcludesRustExamplesByDefault(t *testing.T) {
	root := repo(t, map[string]string{
		"Cargo.toml":      "[package]\nname = \"app\"\n",
		"src/lib.rs":      "pub fn keep() {}\n",
		"examples/one.rs": "pub fn first() {}\npub fn dup() {}\n",
		"examples/two.rs": "pub fn first() {}\npub fn dup() {}\n",
	})

	stdout, _ := runCode(t, 0, "check", "--format", "json", "--min-nodes", "20", root)
	r := decode(t, stdout)
	if r.Summary.Candidates != 0 || len(r.Candidates) != 0 {
		t.Fatalf("report = %+v, want no example candidates by default", r)
	}
}

func TestCheckIncludesRustExamplesWithTestsFlag(t *testing.T) {
	root := repo(t, map[string]string{
		"Cargo.toml":      "[package]\nname = \"app\"\n",
		"src/lib.rs":      "pub fn keep() {}\n",
		"examples/one.rs": "pub fn first() {}\npub fn dup() {}\n",
		"examples/two.rs": "pub fn first() {}\npub fn dup() {}\n",
	})

	stdout, _ := runCode(t, 1, "check", "--format", "json", "--min-nodes", "20", "--tests", root)
	r := decode(t, stdout)
	if r.Summary.Candidates == 0 || len(r.Candidates) == 0 {
		t.Fatalf("report = %+v, want example candidates with --tests", r)
	}
	for _, c := range r.Candidates {
		for _, occ := range c.Occurrences {
			if occ.File[:len("examples/")] != "examples/" {
				t.Fatalf("occurrence = %+v, want only examples", occ)
			}
		}
	}
}
