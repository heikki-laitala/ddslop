package cli

import (
	"strings"
	"testing"

	"github.com/heikki-laitala/ddslop/internal/report"
)

func TestCheckRustExampleOptIn(t *testing.T) {
	const program = "fn main() { let value = 42; println!(\"{}\", value); }\n"
	root := repo(t, map[string]string{
		"nested/Cargo.toml":              "[package]\nname = \"sample\"\npublish = false\n",
		"nested/examples/first.rs":       program,
		"nested/examples/second/main.rs": program,
		"nested/src/examples/first.rs":   program,
		"nested/src/examples/second.rs":  program,
	})
	for _, flags := range [][]string{nil, {"--tests"}, {"--examples"}} {
		args := append([]string{"check", "--format", "json", "--min-nodes", "1"}, flags...)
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
		wantExamples := len(flags) > 0 && flags[0] == "--examples"
		if paths["nested/examples/first.rs"] != wantExamples ||
			paths["nested/examples/second/main.rs"] != wantExamples ||
			!paths["nested/src/examples/first.rs"] || !paths["nested/src/examples/second.rs"] {
			t.Errorf("flags %v: exact clone paths = %v", flags, paths)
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
