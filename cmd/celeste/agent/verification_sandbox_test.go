package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/sandbox"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/loop"
)

func TestVerificationRequiresSandbox(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	shell := shellrun.Discover(ws, "", "")
	if !shell.Ready() {
		t.Skip("no supported shell")
	}
	t.Cleanup(sandbox.SetAvailableForTest("", false))
	required := true
	env := &loop.Env{Shell: shell, SandboxPolicy: loop.CommandSandbox(ws, &config.Sandbox{Required: &required}, false, nil)}
	r := Runner{env: env}
	state := RunState{Options: Options{RequireVerification: true, VerificationCommands: []string{"echo unexpected > ran"}, Workspace: ws}}
	ok, _ := r.runVerificationPhase(t.Context(), &state)
	require.False(t, ok)
	require.Len(t, state.Verification, 1)
	require.False(t, state.Verification[0].Passed)
	require.Contains(t, state.Verification[0].Output, "required OS sandbox unavailable")
	require.NoFileExists(t, filepath.Join(ws, "ran"))
	other := t.TempDir()
	result := verifyWithShell(t.Context(), other, "echo unexpected > ran", time.Second, shell, &env.SandboxPolicy)
	require.Contains(t, result.Output, "workspace changed")
	require.NoFileExists(t, filepath.Join(other, "ran"))
}
