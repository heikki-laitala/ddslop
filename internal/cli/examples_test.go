package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCheckRustExamplesOptIn(t *testing.T) {
	root := repo(t, map[string]string{
		"crates/demo/Cargo.toml":              "[package]\nname = \"demo\"\n",
		"crates/demo/src/examples/users.rs":   users,
		"crates/demo/src/examples/orders.rs":  orders,
		"crates/demo/examples/flat.rs":        users,
		"crates/demo/examples/nested/main.rs": orders,
	})

	for _, mode := range []string{"", "--tests", "--examples", ""} {
		args := []string{"check", "--format", "json", "--min-nodes", "20"}
		want := 2
		if mode != "" {
			args = append(args, mode)
		}
		if mode == "--examples" {
			want = 4
		}
		stdout, _ := runCode(t, 1, append(args, root)...)
		r := decode(t, stdout)
		if len(r.Candidates) != 1 || len(r.Candidates[0].Occurrences) != want ||
			r.Summary.Files != want || r.Summary.Units != want {
			t.Errorf("mode %q: want one clone with %d occurrences, files and units; got %s", mode, want, stdout)
		}
		for _, c := range r.Candidates {
			for _, o := range c.Occurrences {
				if mode != "--examples" && strings.HasPrefix(filepath.ToSlash(o.File), "crates/demo/examples/") {
					t.Errorf("mode %q: example occurrence %s", mode, o.File)
				}
			}
		}
	}
}

func TestCheckRustExamplesPreserveProductionEvidence(t *testing.T) {
	const library = `pub fn used_only_by_demo() -> u8 { 13 }
pub fn used_locally_and_by_demo() -> u8 { 27 }
pub fn genuinely_unused() -> u8 { 42 }
fn local() -> u16 { 2 * used_locally_and_by_demo() as u16 }

pub trait Store { fn write(&self); }
pub struct Disk;
impl Store for Disk { fn write(&self) {} }

trait Ambiguous { fn load(&self); }
struct Memory;
impl Ambiguous for Memory { fn load(&self) {} }
`
	const example = `struct Fake;
impl demo::Store for Fake { fn write(&self) {} }
trait Ambiguous { fn other(&self); }
fn main() {
    let _ = demo::used_only_by_demo();
    let _ = demo::used_locally_and_by_demo();
}
pub fn unused_example_helper() -> u8 { 99 }
`
	files := map[string]string{
		"Cargo.toml": "[package]\nname = \"demo\"\npublish = false\n",
		"src/lib.rs": library,
	}
	control := repo(t, files)
	files["examples/io.rs"] = example
	root := repo(t, files)

	for _, tc := range []struct {
		root string
		flag string
		want []string
	}{
		{root: control, want: []string{
			"rust dead-code [src/lib.rs genuinely_unused]",
			"rust dead-code [src/lib.rs used_only_by_demo]",
			"rust too-public [src/lib.rs used_locally_and_by_demo]",
			"rust single-impl-trait [src/lib.rs Store, src/lib.rs Store for Disk]",
			"rust single-impl-trait [src/lib.rs Ambiguous, src/lib.rs Ambiguous for Memory]",
		}},
		{root: root, want: []string{"rust dead-code [src/lib.rs genuinely_unused]"}},
		{root: root, flag: "--examples", want: []string{
			"rust dead-code [src/lib.rs genuinely_unused]",
			"rust dead-code [examples/io.rs unused_example_helper]",
		}},
	} {
		args := []string{"check", "--format", "json"}
		if tc.flag != "" {
			args = append(args, tc.flag)
		}
		stdout, _ := runCode(t, 1, append(args, tc.root)...)
		got := candidateLines(decode(t, stdout), "dead-code", "too-public", "single-impl-trait")
		slices.Sort(got)
		slices.Sort(tc.want)
		if !slices.Equal(got, tc.want) {
			t.Errorf("check %q %s: got %v, want %v", tc.flag, tc.root, got, tc.want)
		}
	}
}
