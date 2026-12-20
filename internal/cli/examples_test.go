package cli

import (
	"strings"
	"testing"

	"github.com/heikki-laitala/ddslop/internal/report"
)

const exampleBody = `pub fn prepare() -> u32 {
    let mut total = 0;
    for n in 1..10 {
        total += n * n;
    }
    total
}
`

func TestCheckRustExamplesOptIn(t *testing.T) {
	root := repo(t, map[string]string{
		"crates/demo/Cargo.toml":              "[package]\nname = \"demo\"\n",
		"crates/demo/examples/first.rs":       exampleBody,
		"crates/demo/examples/second/main.rs": exampleBody,
	})
	for _, flag := range []string{"--examples", "--examples=false", "--tests", ""} {
		args := []string{"check", "--format", "json", "--min-nodes", "1"}
		if flag != "" {
			args = append(args, flag)
		}
		code, stdout, stderr := run(append(args, root)...)
		want := 0
		if flag == "--examples" {
			want = 1
		}
		if code != want {
			t.Errorf("%q: exit = %d, want %d\n%s%s", flag, code, want, stdout, stderr)
		}
	}
}

func TestCheckKeepsRustExampleEvidence(t *testing.T) {
	production := strings.Replace(directoryStore, "trait DirectoryStore", "pub trait DirectoryStore", 1)
	for name, example := range map[string]string{
		"use":            "fn main() { demo::prepare(); }",
		"implementation": "struct Fake; impl demo::DirectoryStore for Fake { fn put(&mut self, _: String) {} }",
		"ambiguity":      "trait DirectoryStore { fn get(&self); }",
	} {
		t.Run(name, func(t *testing.T) {
			root := repo(t, map[string]string{
				"Cargo.toml":       "[package]\nname = \"demo\"\npublish = false\n",
				"src/lib.rs":       production + "\npub fn prepare() {}\n",
				"examples/demo.rs": example,
			})
			code, stdout, stderr := run("check", "--format", "json", root)
			if code == 2 {
				t.Fatal(stderr)
			}
			var r report.Report
			decodeInto(t, stdout, &r)
			for _, c := range r.Candidates {
				switch {
				case name == "use" && c.Occurrences[0].Name == "prepare":
					t.Errorf("example call must protect prepare: %+v", c)
				case name != "use" && c.Kind == "single-impl-trait":
					t.Errorf("example declarations must protect DirectoryStore: %+v", c)
				}
			}
		})
	}
}

func TestCheckKeepsBuildScriptModulesUnderExamples(t *testing.T) {
	root := repo(t, map[string]string{
		"Cargo.toml":              "[package]\nname = \"demo\"\n",
		"build.rs":                "#[path = \"examples/support/mod.rs\"] mod support;\nfn main() { support::prepare(); }",
		"examples/support/mod.rs": exampleBody,
		"examples/demo.rs":        exampleBody,
		"src/lib.rs":              exampleBody,
	})
	requireRustProductionClone(t, root, "examples/support/mod.rs")
}

func TestCheckKeepsPlacedBuildScriptModulesUnderExamples(t *testing.T) {
	root := repo(t, map[string]string{
		"Cargo.toml":              "[package]\nname = \"demo\"\nbuild = \"examples/build.rs\"\n",
		"examples/build.rs":       "#[path = \"support/mod.rs\"] mod support;\nfn main() { support::prepare(); }",
		"examples/support/mod.rs": exampleBody,
		"src/lib.rs":              exampleBody,
	})
	requireRustProductionClone(t, root, "examples/support/mod.rs")
}

func TestCheckKeepsCargoBinaryUnderExamples(t *testing.T) {
	root := repo(t, map[string]string{
		"Cargo.toml":       "[package]\nname = \"demo\"\n\n[[bin]]\nname = \"tool\"\npath = \"examples/tool.rs\"\n",
		"examples/tool.rs": exampleBody + "\nfn main() { prepare(); }\n",
		"src/lib.rs":       exampleBody,
	})
	requireRustProductionClone(t, root, "examples/tool.rs")
}

func requireRustProductionClone(t *testing.T, root, file string) {
	t.Helper()
	code, stdout, stderr := run("check", "--format", "json", "--min-nodes", "1", root)
	if code != 1 {
		t.Fatalf("exit = %d, want a production clone\n%s%s", code, stdout, stderr)
	}
	var r report.Report
	decodeInto(t, stdout, &r)
	for _, c := range r.Candidates {
		if len(c.Occurrences) == 2 && c.Occurrences[0].File == file && c.Occurrences[1].File == "src/lib.rs" {
			return
		}
	}
	t.Errorf("expected a clone of %s and the library only\n%s", file, stdout)
}

func TestCheckRustExampleFindingsExcludedFromHealth(t *testing.T) {
	root := repo(t, map[string]string{
		"Cargo.toml":       "[package]\nname = \"demo\"\n",
		"examples/demo.rs": directoryStore + "\nfn main() {}\n",
	})
	for _, tc := range []struct {
		flag string
		want int
	}{{"--examples=false", 0}, {"--examples", 1}} {
		code, stdout, stderr := run("check", "--format", "json", tc.flag, root)
		if code == 2 {
			t.Fatal(stderr)
		}
		var r report.Report
		decodeInto(t, stdout, &r)
		if got := r.Summary.Health.SingleImplTraits; got != tc.want {
			t.Errorf("%s: health counts %d single-implementation traits, want %d", tc.flag, got, tc.want)
		}
	}
}

func TestCheckInlineExampleModule(t *testing.T) {
	for _, tc := range []struct{ file, parent, relative string }{
		{"src/lib.rs", "src/bridge/.keep", "../../examples/shared.rs"},
		{"src/bin/tool.rs", "src/bin/bridge/.keep", "../../../examples/shared.rs"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			files := map[string]string{
				"Cargo.toml":         "[package]\nname = \"demo\"\n",
				"src/lib.rs":         exampleBody,
				tc.parent:            "",
				"examples/shared.rs": exampleBody,
			}
			files[tc.file] += "\npub mod bridge { #[path = \"" + tc.relative + "\"] pub mod shared; }"
			requireRustProductionClone(t, repo(t, files), "examples/shared.rs")
		})
	}
}

func TestCheckExampleOnly(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"integration test": {"tests/it.rs": `#[path = "../examples/common/mod.rs"] mod common;`, "examples/common/mod.rs": exampleBody},
		"benchmark":        {"benches/bench.rs": `#[path = "../examples/common/mod.rs"] mod common;`, "examples/common/mod.rs": exampleBody},
		"workspace":        {"Cargo.toml": "[workspace]\nmembers = [\"examples/*\"]\n", "examples/app/Cargo.toml": "[package]\nname = \"app\"\n", "examples/app/src/main.rs": exampleBody + "fn main() {}\n"},
		"explicit target module": {
			"Cargo.toml":           "[package]\nname = \"demo\"\n[[example]]\nname = \"demo\"\npath = \"demos/run.rs\"\n",
			"demos/run.rs":         "mod support; fn main() {}",
			"demos/support/mod.rs": exampleBody,
		},
		"explicit target": {"Cargo.toml": "[package]\nname = \"demo\"\n[[example]]\nname = \"demo\"\npath = \"demos/run.rs\"\n", "demos/run.rs": exampleBody + "fn main() {}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			files["src/lib.rs"] = exampleBody
			root := repo(t, files)
			runCode(t, 0, "check", "--min-nodes", "1", root)
			runCode(t, 1, "check", "--examples", "--min-nodes", "1", root)
		})
	}
}

func TestCheckExampleFlow(t *testing.T) {
	demo, _, _ := strings.Cut(featureService, "    async fn update")
	_, helpers, _ := strings.Cut(featureService, "fn validate_create")
	demo = strings.NewReplacer("Service", "Demo", "create", "demo", "update", "other", "store_write", "store_example").Replace(demo + "}\nfn validate_create" + helpers)
	root := repo(t, map[string]string{
		"api/src/generated/server.rs": featureAPI,
		"svc/Cargo.toml":              "[package]\nname = \"svc\"\n",
		"svc/src/lib.rs":              featureService,
		"svc/examples/demo.rs":        demo,
	})
	for _, tc := range []struct {
		flag string
		want int
	}{{"--examples=false", 2}, {"--examples", 3}} {
		stdout, _ := runCode(t, 1, "check", "--format", "json", "--min-nodes", "10", tc.flag, root)
		flows := flowCandidates(t, stdout)
		if len(flows) != 1 || len(flows[0].Occurrences) != tc.want {
			t.Errorf("%s: got %d flows, want one with %d entries", tc.flag, len(flows), tc.want)
		}
	}
}

func TestCheckConditionalExampleModule(t *testing.T) {
	for name, decl := range map[string]string{
		"block":  `pub fn run() -> u32 { #[path = "../examples/shared.rs"] mod shared; shared::prepare() }`,
		"inline": `pub mod bridge { #[path = "../../examples/shared.rs"] pub mod shared; }`,
		"direct": `#[path = "../examples/shared.rs"] pub mod shared;`,
	} {
		t.Run(name, func(t *testing.T) {
			for _, condition := range []string{"unix", "test"} {
				root := repo(t, map[string]string{
					"Cargo.toml":         "[package]\nname = \"demo\"\n",
					"src/lib.rs":         exampleBody + "\n#[cfg(" + condition + ")] " + decl,
					"src/bridge/.keep":   "",
					"examples/shared.rs": exampleBody,
				})
				if condition == "unix" {
					requireRustProductionClone(t, root, "examples/shared.rs")
				} else {
					runCode(t, 0, "check", "--min-nodes", "1", root)
					runCode(t, 1, "check", "--tests", "--min-nodes", "1", root)
				}
			}
		})
	}
}

func TestCheckExampleModuleOwnership(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"test helper": {
			"src/lib.rs":         exampleBody + "\n#[cfg(test)] mod support;",
			"src/support.rs":     `#[path = "../examples/shared.rs"] mod shared;`,
			"examples/shared.rs": exampleBody,
		},
		"placed target": {
			"Cargo.toml":         "[package]\nname = \"demo\"\n[[example]]\nname = \"run\"\npath = \"demos/run.rs\"\n",
			"src/lib.rs":         exampleBody,
			"demos/run.rs":       `mod bridge { #[path = "../../shared.rs"] pub mod shared; } fn main() {}`,
			"demos/bridge/.keep": "",
			"shared.rs":          exampleBody,
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := repo(t, files)
			runCode(t, 0, "check", "--min-nodes", "1", root)
			runCode(t, 1, "check", "--examples", "--min-nodes", "1", root)
			if name == "placed target" {
				files["src/lib.rs"] += "\n" + `#[path = "../shared.rs"] pub mod shared;`
				requireRustProductionClone(t, repo(t, files), "shared.rs")
			} else {
				runCode(t, 1, "check", "--tests", "--min-nodes", "1", root)
			}
		})
	}
}
