package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAbsPathEmptyStaysEmpty(t *testing.T) {
	if got := absPath(""); got != "" {
		t.Errorf("absPath(\"\") = %q, want \"\"", got)
	}
}

func TestAbsPathMakesRelativeAbsolute(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	got := absPath("examples/folders/left")
	want := filepath.Join(wd, "examples/folders/left")
	if got != want {
		t.Errorf("absPath(%q) = %q, want %q", "examples/folders/left", got, want)
	}
	if !filepath.IsAbs(got) {
		t.Errorf("absPath(%q) = %q, not absolute", "examples/folders/left", got)
	}
}

func TestAbsPathKeepsAlreadyAbsolute(t *testing.T) {
	abs := filepath.Join(string(filepath.Separator), "already", "absolute")
	if got := absPath(abs); got != abs {
		t.Errorf("absPath(%q) = %q, want unchanged", abs, got)
	}
}

// TestAbsPathSurvivesDirectoryChange is the regression this exists for:
// a session saved while the process ran from one working directory must
// still resolve once restored after a later run started from another.
func TestAbsPathSurvivesDirectoryChange(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	sub := filepath.Join(dir1, "left")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldWd)

	if err := os.Chdir(dir1); err != nil {
		t.Fatal(err)
	}
	saved := absPath("left") // what State() would store, run from dir1

	if err := os.Chdir(dir2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(saved); err != nil {
		t.Fatalf("saved path %q does not resolve after changing directory to %q: %v", saved, dir2, err)
	}
}
