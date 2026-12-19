package cli

import "testing"

func TestCheckIncludesRustExamplesOnlyWithTests(t *testing.T) {
	root := repo(t, map[string]string{
		"examples/users.rs":              users,
		"nested/examples/orders/main.rs": orders,
		"src/lib.rs":                     unrelated,
		"cmd/app/main.go":                "package main\nfunc main() {}\n",
	})

	stdout, _ := runCode(t, 0, "check", "--format", "json", "--min-nodes", "20", root)
	if got := decode(t, stdout).Summary.Units; got != 2 {
		t.Errorf("default check analysed %d functions, want the Rust library and Go command", got)
	}

	stdout, _ = runCode(t, 1, "check", "--format", "json", "--min-nodes", "20", "--tests", root)
	r := decode(t, stdout)
	if len(r.Candidates) != 1 || len(r.Candidates[0].Occurrences) != 2 {
		t.Fatalf("with --tests: want one clone of the two examples, got %+v", r.Candidates)
	}
}
