package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
)

func TestSetModeErrorPointsToMigrationGuide(t *testing.T) {
	assert.NoError(t, setModeError(""))
	err := setModeError("claw")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--set-mode was removed in celeste 2.0")
	assert.Contains(t, err.Error(), "MIGRATING-2.0.md")
}

func TestResolveMaxIterFlags(t *testing.T) {
	var warn bytes.Buffer
	n, err := resolveMaxIterFlags(-1, -1, &warn)
	assert.NoError(t, err)
	assert.Equal(t, -1, n)
	assert.Empty(t, warn.String())

	n, err = resolveMaxIterFlags(15, -1, &warn)
	assert.NoError(t, err)
	assert.Equal(t, 15, n)

	n, err = resolveMaxIterFlags(-1, 9, &warn)
	assert.NoError(t, err)
	assert.Equal(t, 9, n)
	assert.Contains(t, warn.String(), "--set-claw-max-iterations is deprecated; use --set-max-tool-iterations")

	warn.Reset()
	n, _ = resolveMaxIterFlags(20, 9, &warn)
	assert.Equal(t, 20, n, "the new flag wins")

	_, err = resolveMaxIterFlags(0, -1, &warn)
	assert.Error(t, err)
	_, err = resolveMaxIterFlags(-1, 0, &warn)
	assert.Error(t, err)
}

// M5: the error must name the flag the user actually typed, not always
// --set-max-tool-iterations.
func TestResolveMaxIterFlagsNamesTheFlagTheUserTyped(t *testing.T) {
	var warn bytes.Buffer

	_, err := resolveMaxIterFlags(0, -1, &warn)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--set-max-tool-iterations must be greater than zero")

	_, err = resolveMaxIterFlags(-1, 0, &warn)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--set-claw-max-iterations must be greater than zero")
}

// M5: a negative value (typed by the user; -1 alone means "not given") must
// be rejected with an error, not silently treated as "not given" and
// ignored — that let --set-max-tool-iterations -5 do nothing at all.
func TestResolveMaxIterFlagsRejectsNegativeValues(t *testing.T) {
	var warn bytes.Buffer

	_, err := resolveMaxIterFlags(-5, -1, &warn)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--set-max-tool-iterations must be greater than zero")

	_, err = resolveMaxIterFlags(-1, -5, &warn)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--set-claw-max-iterations must be greater than zero")
}

func TestRemovedTemplatesError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	// createConfigTemplate writes into ~/.celeste but does not create it.
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".celeste"), 0o700))
	for _, name := range []string{"celeste-classic", "celeste-claw", "CELESTE-CLAW"} {
		err := createConfigTemplate(name)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "removed in celeste 2.0")
	}
	_, statErr := os.Stat(filepath.Join(home, ".celeste", "config.celeste-claw.json"))
	assert.True(t, os.IsNotExist(statErr), "no profile may be written")
	require.NoError(t, createConfigTemplate("openai"), "live templates still work")
}

// configCommandEnv makes TestConfigCommandHelper run `celeste config`, so a
// test can watch its exit status, output and stdin from outside the process.
const configCommandEnv = "CELESTE_TEST_CONFIG_COMMAND"

// TestConfigCommandHelper runs runConfigCommand with the arguments after
// "--" when a test re-executes this binary; otherwise it does nothing.
func TestConfigCommandHelper(t *testing.T) {
	if os.Getenv(configCommandEnv) != "1" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	runConfigCommand(args)
	os.Exit(0)
}

// runConfigSubprocess runs `celeste config args...` in a child process with
// HOME set to home and stdin fed from stdin.
func runConfigSubprocess(t *testing.T, home, stdin string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestConfigCommandHelper$", "--"}, args...)...)
	cmd.Env = append(os.Environ(), configCommandEnv+"=1", "HOME="+home, "USERPROFILE="+home)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// The management key never travels on argv, where the process list and
// shell history show it (Aikido 806869630): a value given there is
// refused and nothing is saved.
func TestSetManagementKeyRefusesValueOnArgv(t *testing.T) {
	home := t.TempDir()
	for _, args := range [][]string{
		{"--set-management-key", "xai-argv-secret"},
		{"--set-management-key=xai-argv-secret"},
		{"-set-management-key", "xai-argv-secret"},
	} {
		out, err := runConfigSubprocess(t, home, "", args...)
		require.Error(t, err, "%v must fail; output:\n%s", args, out)
		assert.Contains(t, out, "no longer takes the key", args)
		assert.Contains(t, out, "celeste config --set-management-key <", args)
	}
	data, _ := os.ReadFile(filepath.Join(home, ".celeste", "config.json"))
	assert.NotContains(t, string(data), "xai-argv-secret")
}

// A key piped on stdin is read and saved to the profile.
func TestSetManagementKeyReadsPipedStdin(t *testing.T) {
	home := t.TempDir()
	out, err := runConfigSubprocess(t, home, "xai-piped-secret\n", "--set-management-key")
	require.NoError(t, err, out)
	assert.Contains(t, out, "xAI Management API key updated")
	assert.NotContains(t, out, "xai-piped-secret", "the key is not echoed")

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "xai-piped-secret", cfg.XAIManagementAPIKey)
}

// An empty stdin is an error, not an empty key saved over the old one.
func TestSetManagementKeyRefusesEmptyInput(t *testing.T) {
	out, err := runConfigSubprocess(t, t.TempDir(), "", "--set-management-key")
	require.Error(t, err, out)
	assert.Contains(t, out, "no xAI Management API key given")
}

func TestSkipPersonaErrorPointsToMigrationGuide(t *testing.T) {
	assert.NoError(t, skipPersonaError(""))
	err := skipPersonaError("true")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--skip-persona was removed in celeste 2.0")
	assert.Contains(t, err.Error(), "MIGRATING-2.0.md")
}

// config --init checks the profile name the same way LoadNamed does, before
// the template lookup, so a name with a separator or a dot segment gets the
// same "invalid profile name" error everywhere.
func TestCreateConfigTemplateRejectsInvalidProfileName(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".celeste"), 0o700))
	for _, name := range []string{"../x", "a/b", `a\b`, ".."} {
		err := createConfigTemplate(name)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "invalid profile name", name)
	}
}

func TestVeniceFirstRunAndModelChoice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	require.NoError(t, createConfigTemplate("venice"))
	require.Error(t, createConfigTemplate("venice"))
	cfg, err := config.LoadNamed("venice")
	require.NoError(t, err)
	require.Equal(t, "https://api.venice.ai/api/v1", cfg.BaseURL)
	cfg.APIKey = "in-memory-fixture"
	require.NoError(t, config.SaveModelChoice(cfg, cfg.BaseURL, "deepseek-v4-1-flash", ""))
	require.Error(t, config.SaveModelChoice(cfg, "https://other.invalid", "wrong", ""))
	require.Error(t, config.SaveModelChoice(cfg, cfg.BaseURL, "wrong", "rejected-trial"))
	data, err := os.ReadFile(config.NamedConfigPath("venice"))
	require.NoError(t, err)
	require.NotContains(t, string(data), "in-memory-fixture")
	require.Contains(t, string(data), "deepseek-v4-1-flash")
	require.NoFileExists(t, filepath.Join(home, ".celeste", "config.json"))
}
