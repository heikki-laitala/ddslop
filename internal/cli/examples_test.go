package cli

import "testing"

func TestCheckSkipsRustExamplesUnlessAsked(t *testing.T) {
	root := repo(t, map[string]string{
		"member/Cargo.toml":              "[package]\nname = \"member\"\nversion = \"0.1.0\"\n",
		"member/src/examples/library.rs": users,
		"member/examples/first.rs":       orders,
		"member/examples/second/main.rs": orders,
	})

	stdout, _ := runCode(t, 0, "check", "--format", "json", "--min-nodes", "20", root)
	if r := decode(t, stdout); r.Summary.Units != 1 {
		t.Errorf("default check analysed %d units, want only the library function", r.Summary.Units)
	}

	stdout, _ = runCode(t, 1, "check", "--format", "json", "--min-nodes", "20", "--tests", root)
	if r := decode(t, stdout); r.Summary.Units != 3 {
		t.Errorf("check --tests analysed %d units, want the library function and both examples", r.Summary.Units)
	}
}
