package cli

import "testing"

func TestCheckIncludesRustExamplesOnlyWithTests(t *testing.T) {
	root := repo(t, map[string]string{
		"nested/Cargo.toml":              "[package]\nname = \"nested\"\n",
		"src/examples/mod.rs":            "fn library_example() {}",
		"examples/users.rs":              users,
		"nested/examples/orders/main.rs": orders,
		"src/lib.rs":                     unrelated,
		"cmd/app/main.go":                "package main\nfunc main() {}\n",
	})

	stdout, _ := runCode(t, 0, "check", "--format", "json", "--min-nodes", "20", root)
	if got := decode(t, stdout).Summary.Units; got != 3 {
		t.Errorf("default check analysed %d functions, want the Rust library, its examples module and the Go command", got)
	}

	stdout, _ = runCode(t, 1, "check", "--format", "json", "--min-nodes", "20", "--tests", root)
	r := decode(t, stdout)
	if len(r.Candidates) != 1 || len(r.Candidates[0].Occurrences) != 2 {
		t.Fatalf("with --tests: want one clone of the two examples, got %+v", r.Candidates)
	}
}

func TestCheckKeepsTraitsRustExamplesImplement(t *testing.T) {
	root := repo(t, map[string]string{
		"Cargo.toml": "[package]\nname = \"demo\"\nversion = \"0.1.0\"\npublish = false\n",
		"src/lib.rs": `pub trait Store { fn put(&self); }
pub struct LibraryStore;
impl Store for LibraryStore { fn put(&self) {} }
`,
		"examples/demo.rs": `use demo::Store;
struct Demo;
impl Store for Demo { fn put(&self) {} }

trait Local { fn show(&self); }
impl Local for Demo { fn show(&self) {} }

fn main() { Demo.put(); Demo.show(); }
`,
	})
	runCode(t, 0, "check", "--format", "json", root)
}
