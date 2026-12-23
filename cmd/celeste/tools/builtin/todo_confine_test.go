package builtin

import (
	"os"
	"path/filepath"
	"testing"
)

// A repo can commit .celeste/tasks.json as a symlink; the auto-allowed todo
// writes must replace it, never write through it (Aikido 806869673).
func TestTodoStoreDoesNotFollowSymlinks(t *testing.T) {
	ws, outside := t.TempDir(), t.TempDir()
	victim := filepath.Join(outside, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, link := range map[string]func(){
		"file": func() {
			os.MkdirAll(filepath.Join(ws, ".celeste"), 0o700)
			os.Symlink(victim, filepath.Join(ws, ".celeste", "tasks.json"))
		},
		"dir": func() {
			os.WriteFile(filepath.Join(outside, "tasks.json"), []byte("keep"), 0o600)
			os.Symlink(outside, filepath.Join(ws, ".celeste"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			os.RemoveAll(filepath.Join(ws, ".celeste"))
			link()
			NewTodoStore(ws).Create("x", "")
			for _, f := range []string{victim, filepath.Join(outside, "tasks.json")} {
				if b, err := os.ReadFile(f); err == nil && string(b) != "keep" {
					t.Fatalf("%s overwritten through symlink: %q", f, b)
				}
			}
		})
	}
}
