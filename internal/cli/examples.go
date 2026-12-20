package cli

import (
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/heikki-laitala/ddslop/internal/codemap"
	"github.com/heikki-laitala/ddslop/internal/index"
	"github.com/heikki-laitala/ddslop/internal/report"
)

// rustExamples identifies Rust files under a Cargo package's examples/
// (or the scan root's examples/ when there is no package). A module used
// by non-example code remains eligible for findings wherever it lives.
func rustExamples(files []index.File, crates *codemap.Packages, tests bool) map[string]bool {
	isPlacedProductionRoot := func(file string) bool {
		file = filepath.ToSlash(file)
		return crates.Libraries.Roots[file] != "" || crates.ProductionRoots[file]
	}
	examples := map[string]bool{}
	var production []index.File
	for _, f := range files {
		if languageOf(f.Path) != "rust" {
			continue
		}
		file := filepath.ToSlash(f.Path)
		example := crates.Examples[crates.Libraries.TargetOf(file)]
		for part := file; part != "." && part != "/"; part = path.Dir(part) {
			if crates.Examples[part] {
				example = true
				break
			}
		}
		if example && !isPlacedProductionRoot(file) {
			examples[f.Path] = true
		} else if tests || !isTestFile(f.Path, crates) {
			production = append(production, f)
		}
	}
	if len(examples) == 0 {
		return examples
	}
	byPath := map[string]index.File{}
	for _, f := range files {
		if examples[f.Path] {
			byPath[f.Path] = f
		}
	}
	for i := 0; i < len(production); i++ {
		f := production[i]
		dir := moduleDir(f.Path)
		// Cargo discovers src/bin/*.rs as crate roots even without [[bin]].
		// A root's inline modules start beside the file, not under its stem.
		parent := filepath.Dir(f.Path)
		implicitBin := filepath.Base(parent) == "bin" && filepath.Base(filepath.Dir(parent)) == "src"
		if implicitBin || filepath.Base(f.Path) == "build.rs" || isPlacedProductionRoot(f.Path) {
			dir = parent
		}
		include := func(child string) {
			if examples[child] {
				delete(examples, child)
				production = append(production, byPath[child])
			}
		}
		for _, name := range f.Modules {
			for _, child := range moduleFiles(f.Path, dir, name) {
				include(child)
			}
		}
		for _, nested := range f.Decls.Reach.NestedPaths {
			include(filepath.Join(dir, nested))
		}
		for _, nested := range f.Decls.Reach.NestedModules {
			parts := strings.Split(nested, "::")
			inner := filepath.Join(append([]string{dir}, parts[:len(parts)-1]...)...)
			for _, child := range moduleFiles(f.Path, inner, parts[len(parts)-1]) {
				include(child)
			}
		}
	}
	return examples
}

// exampleFinding keeps graph and trait resolution independent of reporting:
// narrowing their inputs could make an ambiguous call resolve or make a
// trait implemented by an example look removable.
func exampleFinding(c report.Candidate, examples map[string]bool) bool {
	inExample := func(o report.Occurrence) bool { return examples[o.File] }
	return (c.Target != nil && inExample(*c.Target)) ||
		slices.ContainsFunc(c.Occurrences, inExample) ||
		slices.ContainsFunc(c.Steps, func(s report.Step) bool { return slices.ContainsFunc(s.Occurrences, inExample) })
}
