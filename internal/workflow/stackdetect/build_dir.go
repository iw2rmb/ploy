package stackdetect

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/iw2rmb/ploy/internal/domain/types"
)

// ResolveBuildDir keeps root-level builds authoritative. Only Gradle settings
// identify standalone nested builds; module build scripts are insufficient.
func ResolveBuildDir(workspace, requested string) (string, error) {
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if requested == "" {
		if len(scanWorkspace(workspace).languages) > 0 {
			return ".", nil
		}
		dir, err := nestedGradleBuildDir(root.FS())
		if err != nil {
			return "", err
		}
		requested = dir
	}
	if err := types.ValidateBuildDir(requested); err != nil {
		return "", err
	}
	info, err := root.Stat(requested)
	if err != nil {
		return "", fmt.Errorf("build_dir %q: %w", requested, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("build_dir %q is not a directory", requested)
	}
	// Gate tools report physical paths. Pin that same spelling for source discovery and later jobs.
	physicalRoot, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return "", err
	}
	physicalDir, err := filepath.EvalSymlinks(filepath.Join(physicalRoot, requested))
	if err != nil {
		return "", fmt.Errorf("resolve build_dir %q: %w", requested, err)
	}
	rel, err := filepath.Rel(physicalRoot, physicalDir)
	if err != nil {
		return "", err
	}
	dir := filepath.ToSlash(rel)
	if err := types.ValidateBuildDir(dir); err != nil {
		return "", err
	}
	return dir, nil
}

func nestedGradleBuildDir(checkout fs.FS) (string, error) {
	var candidates []string
	err := fs.WalkDir(checkout, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		if d.Name() != "settings.gradle" && d.Name() != "settings.gradle.kts" {
			return nil
		}
		info, err := fs.Stat(checkout, p)
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		dir := path.Dir(p)
		if len(candidates) == 0 || candidates[len(candidates)-1] != dir {
			candidates = append(candidates, dir)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	switch len(candidates) {
	case 0:
		return ".", nil
	case 1:
		return candidates[0], nil
	default:
		return "", fmt.Errorf("multiple Gradle builds (%s): select one with --build-dir", strings.Join(candidates, ", "))
	}
}
