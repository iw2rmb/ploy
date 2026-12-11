package types

import "testing"

func TestValidateBuildDir(t *testing.T) {
	for _, dir := range []string{"", ".", "services/backend-x0", "folder with spaces"} {
		if err := ValidateBuildDir(dir); err != nil {
			t.Errorf("ValidateBuildDir(%q): %v", dir, err)
		}
	}
	for _, dir := range []string{"/backend", "..", "a/../b", "./backend", "a//b", "a/", "a\\b", "bad\x00dir", "bad\tdir"} {
		if err := ValidateBuildDir(dir); err == nil {
			t.Errorf("ValidateBuildDir(%q) accepted invalid directory", dir)
		}
	}
}
