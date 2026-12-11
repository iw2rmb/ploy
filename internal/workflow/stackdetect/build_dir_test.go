package stackdetect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveBuildDir(t *testing.T) {
	root := t.TempDir()
	write := func(name string) {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(input, want string) {
		t.Helper()
		got, err := ResolveBuildDir(root, input)
		if err != nil || got != want {
			t.Fatalf("ResolveBuildDir(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	external := filepath.Join(t.TempDir(), "pyproject.toml")
	if err := os.WriteFile(external, []byte("[project]\nrequires-python = \">=3.12\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(root, "pyproject.toml")); err != nil {
		t.Fatal(err)
	}
	write("backend/settings.gradle.kts")
	write("backend/app/build.gradle.kts")
	check("", "backend")
	check(".", ".")
	write("demo/settings.gradle")
	if _, err := ResolveBuildDir(root, ""); err == nil || !strings.Contains(err.Error(), "backend, demo") {
		t.Fatalf("ambiguous selection: %v", err)
	}
	check("backend", "backend")
	if err := os.Symlink("backend", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	check("alias", "backend")
	check("alias/app", "backend/app")
	if err := os.Symlink("../", filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	write("pom.xml")
	check("", ".")
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "outside")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"outside", "escape", "missing", "../escape", "pom.xml"} {
		if _, err := ResolveBuildDir(root, name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
}
