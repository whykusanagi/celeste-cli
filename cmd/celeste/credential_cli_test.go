package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCredentialCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CELESTE_API_KEY", "")
	out, err := runConfigSubprocess(t, home, "private-cli-canary\n", "--set-key-stdin")
	require.NoError(t, err, out)
	require.NotContains(t, out, "private-cli")
	out, err = runConfigSubprocess(t, home, "", "--show")
	require.NoError(t, err, out)
	require.Contains(t, out, "set (file)")
	require.NotContains(t, out, "private-cli")
	out, err = runConfigSubprocess(t, home, "", "--delete-key")
	require.NoError(t, err, out)
	out, err = runConfigSubprocess(t, home, "", "--show")
	require.NoError(t, err, out)
	require.Contains(t, out, "(not set)")
}

func TestGrokSetupKeepsProfileInInstructions(t *testing.T) {
	out, err := runConfigSubprocess(t, t.TempDir(), "", "--init", "grok")
	require.NoError(t, err, out)
	for _, command := range []string{"config --set-key-stdin", "config --set-management-key", "collections list", "chat"} {
		require.Contains(t, out, "celeste -config grok "+command)
	}
}
