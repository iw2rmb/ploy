package types

import (
	"fmt"
	"io/fs"
	"strings"
	"unicode"
)

// An omitted build_dir requests automatic selection from the source checkout.
func ValidateBuildDir(dir string) error {
	if dir != "" && (!fs.ValidPath(dir) || strings.ContainsRune(dir, '\\') || strings.IndexFunc(dir, unicode.IsControl) >= 0) {
		return fmt.Errorf("build_dir must be a clean checkout-relative directory: %q", dir)
	}
	return nil
}
