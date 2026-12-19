package cli

import (
	"strings"
	"testing"
)

func TestCheckLeavesOutRustExamplesByDefault(t *testing.T) {
	root := repo(t, map[string]string{
		"Cargo.toml":         "[package]\nname = \"app\"\n",
		"src/lib.rs":         "pub fn run() { helper::one(); }\nmod helper { pub fn one() {} }\n",
		"examples/first.rs":  "pub fn run_example() { helper::one(); }\nmod helper { pub fn one() {} }\n",
		"examples/second.rs": "pub fn run_example() { helper::one(); }\nmod helper { pub fn one() {} }\n",
	})

	stdout, _ := runCode(t, 0, "check", "--format", "json", "--min-nodes", "20", root)
	r := decode(t, stdout)
	for _, candidate := range r.Candidates {
		for _, occurrence := range candidate.Occurrences {
			if strings.HasPrefix(occurrence.File, "examples/") {
				t.Fatalf("default check reported example occurrence: %+v", occurrence)
			}
		}
	}
}
