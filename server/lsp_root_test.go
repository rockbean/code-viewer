package main

import (
	"os"
	"path/filepath"
	"testing"
)

func mkdirAll(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func touch(t *testing.T, p string) {
	t.Helper()
	mkdirAll(t, filepath.Dir(p))
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLSPRootFor(t *testing.T) {
	repo := t.TempDir()
	setRepo(repo, true, "")
	defer setRepo("", false, "")

	// Xcode project in a subfolder: a Swift file under it resolves to that folder.
	mkdirAll(t, filepath.Join(repo, "Example", "Clocket.xcodeproj"))
	touch(t, filepath.Join(repo, "Example", "Clocket", "ViewController.swift"))
	if got := lspRootFor("swift", "Example/Clocket/ViewController.swift"); got != "Example" {
		t.Errorf("swift root = %q, want Example", got)
	}

	// A file with no marker above it resolves to the repository.
	touch(t, filepath.Join(repo, "docs", "a.swift"))
	if got := lspRootFor("swift", "docs/a.swift"); got != "" {
		t.Errorf("swift root without marker = %q, want repository root", got)
	}

	// go.mod in server/: a Go file there resolves to server; a root-level file to the repository.
	touch(t, filepath.Join(repo, "server", "go.mod"))
	touch(t, filepath.Join(repo, "server", "main.go"))
	if got := lspRootFor("go", "server/main.go"); got != "server" {
		t.Errorf("go root = %q, want server", got)
	}
	touch(t, filepath.Join(repo, "tool.go"))
	if got := lspRootFor("go", "tool.go"); got != "" {
		t.Errorf("root-level go root = %q, want repository root", got)
	}

	// A marker of another language does not count.
	touch(t, filepath.Join(repo, "lib", "Cargo.toml"))
	touch(t, filepath.Join(repo, "lib", "x.go"))
	if got := lspRootFor("go", "lib/x.go"); got != "" {
		t.Errorf("go root ignores Cargo.toml: got %q", got)
	}
}

func TestSessionRootRejectsEscapes(t *testing.T) {
	repo := t.TempDir()
	setRepo(repo, true, "")
	defer setRepo("", false, "")
	for _, bad := range []string{"../x", "/etc", "a/../../b"} {
		if _, err := sessionRoot(bad); err == nil {
			t.Errorf("sessionRoot(%q) should be refused", bad)
		}
	}
	mkdirAll(t, filepath.Join(repo, "Example"))
	if got, err := sessionRoot("Example"); err != nil || got != "Example" {
		t.Errorf("sessionRoot(Example) = %q, %v", got, err)
	}
	if got, err := sessionRoot(""); err != nil || got != "" {
		t.Errorf("sessionRoot(\"\") = %q, %v", got, err)
	}
}
