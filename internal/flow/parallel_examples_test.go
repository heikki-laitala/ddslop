package flow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/heikki-laitala/ddslop/internal/unit"
)

func TestParallelExcludesExampleEntriesAndSteps(t *testing.T) {
	const steps = 5
	var g Graph
	for entry, file := range []string{"src/a.rs", "src/b.rs", "examples/demo.rs"} {
		for step := range steps {
			stepFile := file
			if entry == 1 && step == 1 {
				stepFile = "examples/helper.rs"
			}
			g.Units = append(g.Units, unit.Unit{
				File: stepFile, Name: fmt.Sprintf("feature%d_step%d", entry, step),
				Entry: step == 0, Nodes: 20, Seq: []uint32{uint32(step + 1)},
			})
			var callees []int
			if step+1 < steps {
				callees = []int{len(g.Units)}
			}
			g.Callees = append(g.Callees, callees)
		}
	}
	for _, include := range []bool{false, true} {
		opts := ParallelOptions{Depth: steps, MinNodes: 10, MinSteps: 4, MinCover: 0.2, MinStepSim: 0.7, SharedFraction: 0.25}
		wantEntries, wantSteps := 3, 5
		if !include {
			opts.ExcludeFile = func(file string) bool { return strings.HasPrefix(file, "examples/") }
			wantEntries, wantSteps = 2, 4
		}
		got := g.Parallel(g.Entries(nil), opts)
		if len(got) != 1 || len(got[0].Entries) != wantEntries || len(got[0].Steps) != wantSteps {
			t.Fatalf("include examples = %v: got %+v, want one family with %d entries and %d steps", include, got, wantEntries, wantSteps)
		}
		if !include {
			for _, step := range got[0].Steps {
				for _, id := range step.Units {
					if id >= 0 && opts.ExcludeFile(g.Units[id].File) {
						t.Errorf("unexpected example step %s", g.Units[id].File)
					}
				}
			}
		}
	}
}
