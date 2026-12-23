package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestServeWorkspace: a chosen --workspace is honoured even when sensitive
// (with a warning); started in home without one, serve falls back to
// ~/celeste-workspace; a plain project directory is used as is (Aikido
// 806869608).
func TestServeWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.Mkdir(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}

	ws, warning, err := serveWorkspace(home)
	if err != nil || ws != home || !strings.Contains(warning, "home directory") {
		t.Fatalf("chosen home: ws=%q warning=%q err=%v, want home served with a warning", ws, warning, err)
	}

	t.Chdir(home)
	ws, warning, err = serveWorkspace("")
	want := filepath.Join(home, fallbackWorkspaceName)
	if err != nil || ws != want || !strings.Contains(warning, "--workspace") {
		t.Fatalf("started in home: ws=%q warning=%q err=%v, want %q with a warning", ws, warning, err, want)
	}
	if fi, err := os.Stat(want); err != nil || !fi.IsDir() {
		t.Fatalf("fallback workspace not created: %v", err)
	}

	project := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	ws, warning, err = serveWorkspace("")
	if err != nil || warning != "" || filepath.Base(ws) != "project" {
		t.Fatalf("started in a project: ws=%q warning=%q err=%v, want it served as is", ws, warning, err)
	}

	if _, _, err := serveWorkspace(filepath.Join(home, "missing")); err == nil {
		t.Fatal("a --workspace that does not exist should be refused")
	}
}
