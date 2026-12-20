package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/heikki-laitala/ddslop/internal/report"
)

func TestCheckRustExampleOptIn(t *testing.T) {
	program := "fn main() { let mut value = 42; " +
		strings.Repeat("value = (value * 3 + 1) % 97; ", 8) + "println!(\"{}\", value); }\n"
	root := repo(t, map[string]string{
		"nested/Cargo.toml":              "[package]\nname = \"sample\"\npublish = false\n",
		"nested/examples/first.rs":       program,
		"nested/examples/second/main.rs": program,
		"nested/src/examples/first.rs":   program,
		"nested/src/examples/second.rs":  program,
		"nested/tests/first.rs":          "#[test]\n" + program,
		"nested/tests/second.rs":         "#[test]\n" + program,
		"moved/Cargo.toml": "[package]\nname = \"moved\"\nautoexamples = false\n" +
			"[lib]\npath = \"examples/lib.rs\"\n",
		"moved/examples/lib.rs":   "mod child;\n" + program,
		"moved/examples/child.rs": program,
		"mixed/Cargo.toml": "[package]\nname = \"mixed\"\nedition = \"2024\"\n" +
			"[lib]\npath = \"examples/lib.rs\"\n",
		"mixed/examples/lib.rs":          "mod child;\n" + program,
		"mixed/examples/child/mod.rs":    "mod nested;\n" + program,
		"mixed/examples/child/nested.rs": program,
		"mixed/examples/first.rs":        program,
		"mixed/examples/second/main.rs":  program,
		"tool/Cargo.toml": "[package]\nname = \"tool\"\nautoexamples = false\n" +
			"[[bin]]\nname = \"tool\"\npath = \"examples/tool.rs\"\n" +
			"[[example]]\nname = \"placed\"\npath = \"demos/placed.rs\"\n" +
			"[lib]\npath = \"examples/lib.rs\"\n",
		"tool/examples/lib.rs":          "mod tool;\n" + program,
		"tool/examples/tool/support.rs": program,
		"tool/examples/tool.rs":         "mod support;\n" + program,
		"tool/examples/support.rs":      program,
		"tool/demos/placed.rs":          program,
	})
	for _, flags := range [][]string{nil, {"--tests"}, {"--examples"}, {"--tests", "--examples"}} {
		args := append([]string{"check", "--format", "json"}, flags...)
		stdout, _ := runCode(t, 1, append(args, root)...)
		r := decodeJSON[report.Report](t, stdout)
		paths := map[string]bool{}
		for _, c := range r.Candidates {
			if c.Kind == "exact-clone" {
				for _, o := range c.Occurrences {
					paths[o.File] = true
				}
			}
		}
		for file, want := range map[string]bool{
			"nested/examples/first.rs":       slices.Contains(flags, "--examples"),
			"nested/examples/second/main.rs": slices.Contains(flags, "--examples"),
			"nested/tests/first.rs":          slices.Contains(flags, "--tests"),
			"nested/tests/second.rs":         slices.Contains(flags, "--tests"),
			"nested/src/examples/first.rs":   true,
			"nested/src/examples/second.rs":  true,
			"moved/examples/lib.rs":          true,
			"moved/examples/child.rs":        true,
			"mixed/examples/lib.rs":          true,
			"mixed/examples/child/mod.rs":    true,
			"mixed/examples/child/nested.rs": true,
			"mixed/examples/first.rs":        slices.Contains(flags, "--examples"),
			"mixed/examples/second/main.rs":  slices.Contains(flags, "--examples"),
			"tool/examples/tool.rs":          true,
			"tool/examples/support.rs":       true,
			"tool/examples/tool/support.rs":  true,
			"tool/demos/placed.rs":           slices.Contains(flags, "--examples"),
		} {
			if paths[file] != want {
				t.Errorf("flags %v: exact clone occurrence in %s = %t, want %t", flags, file, paths[file], want)
			}
		}
	}
}

func TestCheckRustExamplesRemainEvidence(t *testing.T) {
	root := repo(t, map[string]string{
		"Cargo.toml": "[package]\nname = \"sample\"\npublish = false\n",
		"src/lib.rs": `
pub fn called_from_example() {}
pub fn only_called_from_example() {}
pub fn unused_production() {}
fn library_code() { called_from_example(); }

pub struct Production;
pub trait Extended { fn use_it(&self); }
impl Extended for Production { fn use_it(&self) {} }
trait Ambiguous { fn first(&self); }
impl Ambiguous for Production { fn first(&self) {} }
trait Control { fn other(&self); }
impl Control for Production { fn other(&self) {} }
`,
		"examples/demo.rs": `
struct Demo;
impl sample::Extended for Demo { fn use_it(&self) {} }
trait Ambiguous { fn second(&self); }
trait ExampleOnly { fn setup(&self); }
impl ExampleOnly for Demo { fn setup(&self) {} }
fn main() { sample::called_from_example(); sample::only_called_from_example(); }
`,
	})
	stdout, _ := runCode(t, 1, "check", "--format", "json", root)
	r := decodeJSON[report.Report](t, stdout)
	got := map[string]bool{}
	for _, c := range r.Candidates {
		got[c.Kind+":"+c.Occurrences[0].Name] = true
		for _, o := range c.Occurrences {
			if strings.HasPrefix(o.File, "examples/") {
				t.Errorf("unexpected example finding: %s in %s", c.Kind, o.File)
			}
		}
	}
	for _, want := range []string{"dead-code:unused_production", "single-impl-trait:Control"} {
		if !got[want] {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	for _, unwanted := range []string{"dead-code:only_called_from_example", "too-public:called_from_example", "single-impl-trait:Extended", "single-impl-trait:Ambiguous"} {
		if got[unwanted] {
			t.Errorf("example supplies evidence against %s", unwanted)
		}
	}
}
