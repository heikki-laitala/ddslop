package cli

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/heikki-laitala/ddslop/internal/flow"
	"github.com/heikki-laitala/ddslop/internal/index"
)

// skippedExamples identifies Rust files under a Cargo package's examples/
// directory, or the scan root's examples/ in a tree without a manifest.
func skippedExamples(files []index.File, libraries flow.Libraries, enabled bool) map[string]bool {
	if enabled {
		return nil
	}
	skipped := map[string]bool{}
	for _, f := range files {
		if languageOf(f.Path) != "rust" {
			continue
		}
		pkg := libraries.PackageOf(f.Path)
		if pkg == "" && len(libraries.Packages) > 0 {
			continue
		}
		prefix := path.Join(pkg, "examples") + "/"
		if !strings.HasPrefix(filepath.ToSlash(f.Path), prefix) {
			continue
		}
		// Cargo can explicitly place a library in examples/.
		if _, _, _, library := libraries.Locate(f.Path); !library {
			skipped[f.Path] = true
		}
	}
	return skipped
}
