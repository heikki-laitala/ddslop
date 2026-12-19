package report

import (
	"strings"
	"testing"
)

func TestWriteCompactIncludesParallelFlowStepFiles(t *testing.T) {
	r := Report{Candidates: []Candidate{{
		Kind:        ParallelFlow,
		Occurrences: []Occurrence{{File: "app/first.go"}, {File: "app/second.go"}},
		Steps: []Step{{Occurrences: []Occurrence{
			{File: "shared/step.go"}, {File: "app/first.go"},
		}}},
	}}}
	var out strings.Builder
	if err := WriteCompact(&out, KeepPath(r, "shared")); err != nil {
		t.Fatal(err)
	}
	want := "files=[\"app/first.go\" \"app/second.go\" \"shared/step.go\"]\n"
	if !strings.HasSuffix(out.String(), want) {
		t.Fatalf("compact output = %q, want suffix %q", out.String(), want)
	}
}
