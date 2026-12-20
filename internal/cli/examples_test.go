package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/heikki-laitala/ddslop/internal/flow"
	"github.com/heikki-laitala/ddslop/internal/report"
)

func TestCheckRustExamples(t *testing.T) {
	const demo = `fn main() {
    let mut values = vec![3, 1, 2];
    values.sort();
    for value in values.iter() {
        println!("{}", value);
    }
    sample::used_by_example();
    sample::example_only_use();
}
`
	root := repo(t, map[string]string{
		"crate/Cargo.toml": "[package]\nname = 'sample'\npublish = false\n",
		"crate/src/lib.rs": `
pub fn used_by_example() {}
pub fn example_only_use() {}
pub fn unused_control() {}
pub fn library_only() {}
fn library_caller() {
    used_by_example();
    library_only();
}

pub trait Shared { fn run(&self); }
pub struct Live;
impl Shared for Live { fn run(&self) {} }

trait Ambiguous { fn start(&self); }
impl Ambiguous for Live { fn start(&self) {} }

trait Control { fn stop(&self); }
impl Control for Live { fn stop(&self) {} }
`,
		"crate/examples/one.rs": demo + `
struct Demo;
impl sample::Shared for Demo { fn run(&self) {} }
trait Ambiguous {}

trait ExampleOnly { fn preview(&self); }
impl ExampleOnly for Demo { fn preview(&self) {} }
`,
		"crate/examples/two/main.rs": demo,
	})
	for _, mode := range []string{"default", "--tests"} {
		t.Run(mode, func(t *testing.T) {
			args := []string{"check", "--format", "json", "--min-nodes", "10"}
			if mode == "--tests" {
				args = append(args, mode)
			}
			stdout, _ := runCode(t, 1, append(args, root)...)
			result := decodeJSON[report.Report](t, stdout)
			var exampleClone, exampleTrait, unusedControl, privateControl, traitControl bool
			inExample := func(o report.Occurrence) bool { return strings.HasPrefix(o.File, "crate/examples/") }
			for _, candidate := range result.Candidates {
				if slices.ContainsFunc(candidate.Occurrences, inExample) && mode == "default" {
					t.Errorf("unexpected example finding: %s %v", candidate.Kind, candidate.Occurrences)
				}
				exampleClone = exampleClone || (candidate.Kind == "exact-clone" && len(candidate.Occurrences) == 2 && slices.ContainsFunc(candidate.Occurrences, inExample))
				for _, occurrence := range candidate.Occurrences {
					switch candidate.Kind {
					case "dead-code", "too-public":
						unusedControl = unusedControl || (candidate.Kind == "dead-code" && occurrence.Name == "unused_control")
						privateControl = privateControl || (candidate.Kind == "too-public" && occurrence.Name == "library_only")
						if occurrence.Name == "used_by_example" || occurrence.Name == "example_only_use" {
							t.Errorf("%s ignores the example's library call", candidate.Kind)
						}
					case "single-impl-trait":
						traitControl = traitControl || occurrence.Name == "Control"
						exampleTrait = exampleTrait || occurrence.Name == "ExampleOnly"
						if occurrence.Name == "Shared" || occurrence.Name == "Ambiguous" {
							t.Errorf("%s ignores the example's trait evidence", occurrence.Name)
						}
					}
				}
			}
			if includeExamples := mode == "--tests"; exampleClone != includeExamples || exampleTrait != includeExamples || !unusedControl || !privateControl || !traitControl {
				t.Errorf("example clone = %v, example trait = %v, unused control = %v, visibility control = %v, trait control = %v\n%s", exampleClone, exampleTrait, unusedControl, privateControl, traitControl, stdout)
			}
		})
	}
}

func TestRustExamplePaths(t *testing.T) {
	libraries := flow.Libraries{
		Packages: map[string]bool{"crate": true, "moved": true, "examples/nested": true},
		Roots:    map[string]string{"moved/examples/lib.rs": "moved"},
	}
	for file, want := range map[string]bool{
		"examples/demo.rs":             true,
		"crate/examples/demo/main.rs":  true,
		"crate/src/examples/helper.rs": false,
		"examples/nested/src/lib.rs":   false,
		"moved/examples/lib.rs":        false,
		"moved/examples/part.rs":       false,
		"examples/main.go":             false,
		"cmd/tool/main.go":             false,
	} {
		if got := rustExample(file, libraries); got != want {
			t.Errorf("rustExample(%q) = %v, want %v", file, got, want)
		}
	}
}
