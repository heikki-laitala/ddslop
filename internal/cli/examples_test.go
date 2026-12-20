package cli

import (
	"slices"
	"strings"
	"testing"
)

const exampleManifest = "[package]\nname = \"demo\"\nversion = \"0.1.0\"\npublish = false\n"

func TestCheckRustExampleCopiesRequireOptIn(t *testing.T) {
	root := repo(t, map[string]string{
		"crates/demo/Cargo.toml":              exampleManifest,
		"crates/demo/examples/first.rs":       users,
		"crates/demo/examples/second/main.rs": orders,
	})
	runCode(t, 0, "check", "--min-nodes", "20", root)
	runCode(t, 0, "check", "--min-nodes", "20", "--tests", root)
	stdout, _ := runCode(t, 1, "check", "--format", "json", "--min-nodes", "20", "--examples", root)
	for _, c := range decode(t, stdout).Candidates {
		if c.Kind == "renamed-clone" && len(c.Occurrences) == 2 {
			runCode(t, 0, "explain", "--min-nodes", "20", "--examples", c.ID, root)
			return
		}
	}
	t.Fatalf("want the example clone with both occurrences:\n%s", stdout)
}

func TestCheckRustExamplesKeepProductionEvidence(t *testing.T) {
	root := repo(t, map[string]string{
		"Cargo.toml": exampleManifest,
		"src/lib.rs": strings.Replace(directoryStore, "trait DirectoryStore", "pub trait DirectoryStore", 1) + `
pub fn used_by_example() {}
pub fn used_inside_library() {}
fn internal_use() { used_inside_library(); }
pub trait SoleImpl {}
pub trait Ambiguous {}
impl Ambiguous for DirectorySession {}
`,
		"examples/consumer.rs": `
use demo::{used_by_example, used_inside_library, SoleImpl};

struct Fake;
impl demo::DirectoryStore for Fake {
    fn put(&mut self, _row: String) {}
}
impl SoleImpl for Fake {}
trait Ambiguous {}
trait ExampleOnly {}
impl ExampleOnly for Fake {}

pub fn example_only() {}
fn main() { used_by_example(); used_inside_library(); }
`,
	})
	stdout, _ := runCode(t, 0, "check", "--format", "json", root)
	if got := decode(t, stdout).Summary.Units; got == 0 {
		t.Fatal("production units were not analysed")
	}
	code, stdout, stderr := run("check", "--format", "json", "--examples", root)
	if code != 1 || !strings.Contains(stdout, "ExampleOnly") {
		t.Fatalf("with --examples: want example trait finding, got exit %d\n%s\n%s", code, stdout, stderr)
	}
}

func TestCheckRustExamplePathModuleRemainsProduction(t *testing.T) {
	for _, fixture := range []struct {
		root, manifest, module string
	}{
		{"src/lib.rs", "", "../examples/shared.rs"},
		{"src/main.rs", "", "../examples/shared.rs"},
		{"src/bin/tool/main.rs", "", "../../../examples/shared.rs"},
		{"examples/tool.rs", "[[bin]]\nname = \"tool\"\npath = \"examples/tool.rs\"\n", "shared.rs"},
		{"examples/lib.rs", "[lib]\npath = \"examples/lib.rs\"\n", "shared.rs"},
	} {
		t.Run(fixture.root, func(t *testing.T) {
			root := repo(t, map[string]string{
				"Cargo.toml":         strings.Replace(exampleManifest, "false", "true", 1) + fixture.manifest,
				fixture.root:         "#[path = \"" + fixture.module + "\"]\npub mod shared;\n" + users,
				"examples/shared.rs": orders,
				"examples/demo.rs":   strings.ReplaceAll(orders, "load_order", "load_demo"),
			})
			for _, opts := range []struct {
				flags []string
				count int
			}{
				{nil, 2},
				{[]string{"--examples"}, 3},
			} {
				args := append([]string{"check", "--format", "json", "--min-nodes", "20"}, opts.flags...)
				stdout, _ := runCode(t, 1, append(args, root)...)
				found := false
				for _, c := range decode(t, stdout).Candidates {
					if c.Kind != "renamed-clone" || len(c.Occurrences) != opts.count {
						continue
					}
					var paths []string
					for _, occurrence := range c.Occurrences {
						paths = append(paths, occurrence.File)
					}
					found = slices.Contains(paths, fixture.root) && slices.Contains(paths, "examples/shared.rs") &&
						slices.Contains(paths, "examples/demo.rs") == (opts.count == 3)
					if found {
						break
					}
				}
				if !found {
					t.Fatalf("with %v: want production clone with %d occurrences:\n%s", opts.flags, opts.count, stdout)
				}
			}
		})
	}
}
