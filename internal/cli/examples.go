package cli

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/heikki-laitala/ddslop/internal/flow"
)

// isRustExample identifies Cargo's conventional example directory. A
// Rust source tree without a manifest can still have examples at its root.
func isRustExample(file string, libraries flow.Libraries) bool {
	if languageOf(file) != "rust" {
		return false
	}
	file = filepath.ToSlash(file)
	if !strings.HasPrefix(file, path.Join(libraries.PackageOf(file), "examples")+"/") {
		return false
	}
	// A manifest can explicitly put its library under examples/.
	_, _, _, library := libraries.Locate(file)
	return !library
}
