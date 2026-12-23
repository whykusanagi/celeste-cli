package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/memories"
)

func TestDirectRecallMigratesFirst(t *testing.T) {
	if os.Getenv("CELESTE_TEST_RECALL_HELPER") == "1" {
		runSkillExecuteCommand([]string{"recall_memory", "--query", "legacy"})
		return
	}
	home := t.TempDir()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	sub := filepath.Join(root, "pkg")
	require.NoError(t, os.Mkdir(sub, 0700))
	require.NoError(t, os.Mkdir(filepath.Join(root, ".git"), 0700))
	sum := sha256.Sum256([]byte(sub))
	old := memories.NewStoreWithBase(filepath.Join(home, ".celeste", "projects", fmt.Sprintf("%x", sum[:8]), "memories"))
	require.NoError(t, old.Save(memories.NewMemory("history", "summary", "project", sub, "legacy body")))
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CELESTE_TEST_RECALL_HELPER", "1")
	cmd := exec.Command(os.Args[0], "-test.run=^TestDirectRecallMigratesFirst$")
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
	require.Contains(t, string(output), "legacy body")
	_, err = old.Load("history")
	require.NoError(t, err)
}
