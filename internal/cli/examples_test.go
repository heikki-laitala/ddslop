package cli

import "testing"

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
