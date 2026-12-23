package loop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/hooks"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/sandbox"
)

func TestCommandSandboxParity(t *testing.T) {
	setupHome(t)
	t.Cleanup(sandbox.SetAvailableForTest("", false))
	ws := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(ws, ".celeste"), 0700))
	repo := config.WorkspaceConfigPath(ws)
	require.NoError(t, os.WriteFile(repo, []byte(`{"sandbox":{"network":false}}`), 0600))
	cfg := sandboxCfg(nil)
	direct := CommandSandbox(ws, nil, false, nil)
	require.True(t, direct.Required && direct.Enabled && !direct.Network)
	for _, mode := range []Mode{ModeAgent, ModeChat, ModeMCPChat} {
		env, _ := setupWithCfg(t, mode, cfg, ws)
		require.Equal(t, direct.Workspace, env.SandboxPolicy.Workspace)
		require.Equal(t, direct.Writable, env.SandboxPolicy.Writable)
		require.True(t, env.SandboxPolicy.Required && env.SandboxPolicy.Enabled && !env.SandboxPolicy.Network)
	}
	require.NoError(t, os.WriteFile(repo, []byte(`{"sandbox":{"required":false,"enabled":false,"network":true,"writable":["../other"]}}`), 0600))
	user := &config.Sandbox{Required: boolPtr(true), Network: boolPtr(false)}
	policy := CommandSandbox(ws, user, true, nil)
	require.True(t, policy.Enabled && policy.Required && !policy.Network)
	require.NotContains(t, policy.Writable, filepath.Join(filepath.Dir(ws), "other"))
	require.NoError(t, os.WriteFile(repo, []byte(`{"sandbox":{"required":true}}`), 0600))
	require.True(t, CommandSandbox(ws, nil, false, nil).Required)
}

func TestTrustedSandboxOptOutDoesNotOverrideRequirement(t *testing.T) {
	home := setupHome(t)
	ws := t.TempDir()
	path := config.WorkspaceConfigPath(ws)
	const body = `{"enabled":false}`
	write(t, path, `{"sandbox":`+body+`}`)
	require.NoError(t, hooks.LoadTrust(home).Approve(hooks.SandboxSource(path, body)))
	settings := &config.Sandbox{Enabled: boolPtr(true)}
	require.False(t, CommandSandbox(ws, settings, true, nil).Enabled)
	settings.Required = boolPtr(true)
	require.True(t, CommandSandbox(ws, settings, true, nil).Enabled)
}
