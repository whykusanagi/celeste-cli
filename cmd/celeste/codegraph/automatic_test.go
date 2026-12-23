package codegraph

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAutomaticLimitPreservesIndex(t *testing.T) {
	ws := t.TempDir()
	idx, err := NewIndexer(ws, filepath.Join(t.TempDir(), "graph.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	file := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(ws, name), []byte("def f():\n    pass\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	file("prior.py")
	if err := idx.UpdateAutomatic(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(ws, "prior.py")); err != nil {
		t.Fatal(err)
	}
	file("one.py")
	file("two.py")
	if err := idx.update(t.Context(), 1); !errors.Is(err, ErrAutomaticLimit) {
		t.Fatal(err)
	}
	rows, err := idx.store.GetAllFiles()
	if err != nil || len(rows) != 1 || rows[0].Path != "prior.py" {
		t.Fatalf("partial scan applied %v %v", rows, err)
	}
	if err := idx.Update(); err != nil {
		t.Fatal(err)
	}
	rows, err = idx.store.GetAllFiles()
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
}

func TestCancelledGraphWalkPreservesIndex(t *testing.T) {
	ws := t.TempDir()
	idx, err := NewIndexer(ws, filepath.Join(t.TempDir(), "graph.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	if err := os.WriteFile(filepath.Join(ws, "a.py"), []byte("def f():\n    pass\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := idx.Update(); err != nil {
		t.Fatal(err)
	}
	for _, run := range []func(context.Context) error{idx.BuildWithContext, idx.UpdateAutomatic} {
		ctx, stop := context.WithCancel(t.Context())
		err = run(WithProgress(ctx, func(string) { stop() }))
		stop()
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		state, err := idx.State()
		if err != nil || state != IndexBuilt {
			t.Fatalf("previous index invalidated %v %v", state, err)
		}
	}
}

func TestAutomaticSizeGuard(t *testing.T) {
	ws := t.TempDir()
	sparse := func(name string, size int64) {
		t.Helper()
		path := filepath.Join(ws, name)
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
	}
	sparse("one.py", maxAutomaticBytes/2)
	sparse("two.js", maxAutomaticBytes/2)
	sparse("skip.py", maxAutomaticBytes+1)
	sparse("ignored.txt", maxAutomaticBytes+1)
	if err := os.WriteFile(filepath.Join(ws, ".gitignore"), []byte("skip.py\n"), 0600); err != nil {
		t.Fatal(err)
	}
	idx, err := NewIndexer(ws, filepath.Join(t.TempDir(), "graph.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	files, err := idx.walkLimited(t.Context(), false, maxAutomaticFiles)
	if err != nil || len(files) != 2 {
		t.Fatalf("threshold or excludes: %v %v", files, err)
	}
	sparse("extra.py", 1)
	if err := idx.UpdateAutomatic(t.Context()); !errors.Is(err, ErrAutomaticSize) {
		t.Fatalf("wanted byte deferral, got %v", err)
	}
	if idx.IndexDeferral() != ErrAutomaticSize {
		t.Fatal("missing reason")
	}
	for _, name := range []string{"one.py", "two.js"} {
		if err := os.Remove(filepath.Join(ws, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := idx.UpdateAutomatic(t.Context()); !errors.Is(err, ErrAutomaticSize) {
		t.Fatalf("implicit retry after deferral: %v", err)
	}
	if _, err := idx.CheckFreshness(t.Context()); !errors.Is(err, ErrAutomaticSize) {
		t.Fatal(err)
	}
	if rows, err := idx.store.GetAllFiles(); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	if err := idx.Update(); err != nil {
		t.Fatal(err)
	}
	if idx.IndexDeferral() != "" {
		t.Fatal("successful manual update did not lift deferral")
	}
}
