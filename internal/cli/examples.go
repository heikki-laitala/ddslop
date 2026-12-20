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

// rustExamples follows both sides of a shared dependency. Discover the
// example trees first, so a helper outside examples/ is not automatically
// a production seed. A production root or import always takes precedence.
func rustExamples(files []index.File, crates *codemap.Packages, tests bool) map[string]bool {
	byPath := map[string]*index.File{}
	var examples, production, other []string
	roots := map[string]bool{}
	for i := range files {
		f := &files[i]
		if languageOf(f.Path) != "rust" {
			continue
		}
		byPath[f.Path] = f
		file := filepath.ToSlash(f.Path)
		parent := path.Dir(file)
		placed := crates.Libraries.Roots[file] != "" || crates.ProductionRoots[file]
		binary := path.Base(parent) == "bin" && path.Base(path.Dir(parent)) == "src"
		implicit := binary || path.Base(file) == "build.rs" || path.Base(parent) == "src" && (path.Base(file) == "lib.rs" || path.Base(file) == "main.rs")
		roots[f.Path] = placed || implicit || crates.Examples[file] || crates.Examples[parent]
		switch {
		case placed:
			production = append(production, f.Path)
		case examplePath(file, crates.Examples):
			examples = append(examples, f.Path)
		case !tests && isTestFile(f.Path, crates):
			continue
		case implicit:
			production = append(production, f.Path)
		default:
			other = append(other, f.Path)
		}
	}
	if len(examples) == 0 {
		return nil
	}
	excluded := moduleTree(examples, byPath, roots, tests)
	for _, file := range other {
		if !excluded[file] {
			production = append(production, file)
		}
	}
	for file := range moduleTree(production, byPath, roots, tests) {
		delete(excluded, file)
	}
	return excluded
}

func examplePath(file string, examples map[string]bool) bool {
	for part := file; part != "." && part != "/"; part = path.Dir(part) {
		if examples[part] {
			return true
		}
	}
	return false
}

// A crate root and a module loaded with #[path] look for children beside
// their file. Ordinary modules use a directory named after the file.
func moduleTree(seeds []string, files map[string]*index.File, roots map[string]bool, tests bool) map[string]bool {
	type module struct {
		file   string
		placed bool
	}
	var queue []module
	found := map[string]bool{}
	seen := map[module]bool{}
	for _, seed := range seeds {
		queue = append(queue, module{seed, roots[seed]})
	}
	for len(queue) > 0 {
		m := queue[0]
		queue = queue[1:]
		f := files[m.file]
		if f == nil || seen[m] {
			continue
		}
		seen[m] = true
		found[m.file] = true
		dir := moduleDir(m.file)
		if m.placed {
			dir = filepath.Dir(m.file)
		}
		for _, dep := range f.Decls.Reach.ModuleDeps {
			if dep.Test && !tests {
				continue
			}
			inner := filepath.Join(dir, dep.Dir)
			if strings.HasSuffix(dep.Entry, ".rs") {
				if dep.Dir == "" {
					inner = filepath.Dir(m.file)
				}
				queue = append(queue, module{filepath.Join(inner, dep.Entry), true})
				continue
			}
			for _, child := range moduleFiles(m.file, inner, dep.Entry) {
				queue = append(queue, module{child, false})
			}
		}
	}
	return found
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
