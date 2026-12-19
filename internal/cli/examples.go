package cli

import (
	"path/filepath"

	"github.com/heikki-laitala/ddslop/internal/flow"
)

// isRustExample recognizes a Cargo package's examples directory, or the
// scan root's examples directory when scanning without a manifest.
func isRustExample(file string, libraries flow.Libraries) bool {
	if languageOf(file) != "rust" {
		return false
	}
	for dir := filepath.Dir(file); dir != "." && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		pkg := filepath.Dir(dir)
		if filepath.Base(dir) == "examples" && (pkg == "." || libraries.Packages[filepath.ToSlash(pkg)]) {
			_, _, _, library := libraries.Locate(file)
			return !library
		}
	}
	return false
}
