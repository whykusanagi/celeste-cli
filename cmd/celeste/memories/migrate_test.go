package memories

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMigrationPreservesOrigins(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, ".git"), 0700))
	cwd := filepath.Join(root, "a", "b")
	require.NoError(t, os.MkdirAll(cwd, 0700))
	other := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(other, ".git"), []byte("gitdir: elsewhere"), 0600))
	store := NewStore(root)
	require.Equal(t, store.BaseDir(), NewStore(cwd).BaseDir())
	require.NotEqual(t, store.BaseDir(), NewStore(other).BaseDir())
	alias := filepath.Join(home, "alias")
	if os.Symlink(cwd, alias) == nil {
		require.Equal(t, store.BaseDir(), NewStore(alias).BaseDir())
	}
	old := NewStoreWithBase(filepath.Join(home, ".celeste", "projects", projectHash(cwd), "memories"))
	require.NoError(t, old.Save(NewMemory("a", "summary", "project", cwd, "first origin")))
	require.NoError(t, old.Save(NewMemory("blank", "legacy", "feedback", "", "legacy unkeyed")))
	require.NoError(t, old.Save(NewMemory("different", "other", "user", other, "unrelated")))
	require.NoError(t, store.Save(NewMemory("a", "original", "project", root, "original note")))
	require.NoError(t, store.Migrate())
	notes, err := store.List()
	require.NoError(t, err)
	require.Len(t, notes, 2)
	require.NoError(t, NewStore(cwd).Migrate())
	require.NoError(t, NewStore(cwd).Migrate())
	notes, err = store.List()
	require.NoError(t, err)
	require.Len(t, notes, 3)
	matches, err := store.Recall(context.Background(), "FiRsT")
	require.NoError(t, err)
	require.Len(t, matches, 1)
	require.NotEqual(t, "a", matches[0].Name)
	require.NoError(t, store.Delete(matches[0].Name))
	require.NoError(t, store.Migrate())
	matches, err = store.Recall(context.Background(), "first")
	require.NoError(t, err)
	require.Empty(t, matches)
	_, err = old.Load("a")
	require.NoError(t, err)
	idx, err := LoadIndex(filepath.Join(store.BaseDir(), "MEMORY.md"))
	require.NoError(t, err)
	require.Len(t, idx.Entries(), 2)
}
