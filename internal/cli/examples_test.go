package cli

import (
	"testing"

	"github.com/heikki-laitala/ddslop/internal/testutil"
)

func TestCheckCargoExamples(t *testing.T) {
	for _, tc := range []struct {
		name string
		dir  string
		want int
	}{
		{"example targets", "examples", 0},
		{"production module", "src/examples", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := repo(t, map[string]string{
				"crates/demo/Cargo.toml":                 "[package]\nname = \"demo\"\n",
				"crates/demo/" + tc.dir + "/one.rs":      users,
				"crates/demo/" + tc.dir + "/two/main.rs": orders,
			})
			args := []string{"check", "--format", "json", "--min-nodes", "20"}
			runCode(t, tc.want, append(args, root)...)
			runCode(t, 1, append(args, "--tests", root)...)
		})
	}
}

func TestCheckKeepsTraitsImplementedByCargoExamples(t *testing.T) {
	root := repo(t, map[string]string{
		"Cargo.toml": "[package]\nname = \"demo\"\npublish = false\n",
		"src/lib.rs": `pub trait Render {
    fn render(&self);
}

pub struct Page;

impl Render for Page {
    fn render(&self) {}
}

trait Paint {
    fn paint(&self);
}

impl Paint for Page {
    fn paint(&self) {}
}

pub trait Preview {
    fn preview(&self);
}
`,
		"examples/demo.rs": `use demo::{Preview, Render};

struct Demo;

impl Render for Demo {
    fn render(&self) {}
}

impl Preview for Demo {
    fn preview(&self) {}
}

trait Paint {
    fn paint(&self);
}

trait Local {
    fn local(&self);
}

impl Local for Demo {
    fn local(&self) {}
}

fn main() {}
`,
	})
	_, stdout, _ := run("check", "--format", "json", root)
	testutil.Lines(t, "single implementations", candidateLines(decode(t, stdout), "single-impl-trait"), nil)
}
