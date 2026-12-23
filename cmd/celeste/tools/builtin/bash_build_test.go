package builtin

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
)

func TestBashToolSelectsRunningCeleste(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CELESTE", "older-build")
	originalPath := os.Getenv("PATH")
	tool := NewBashTool(t.TempDir(), nil)
	tool.shell = shellrun.Discover(tool.workspace, "", "")
	if !tool.shell.Ready() {
		t.Skip("no shell")
	}
	// The Go test binary is the running executable. Give it a pattern
	// that selects no tests, so invoking it here cannot recurse.
	command := `printf '%s\n' "$CELESTE"; celeste -test.run='^$'`
	if tool.shell.PowerShell() {
		command = `Write-Output $env:CELESTE; celeste '-test.run=^$'`
	} else {
		exe = filepath.ToSlash(exe)
	}
	res, err := tool.Execute(t.Context(), map[string]any{"command": command}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := res.Metadata["output"].(string)
	if res.Metadata["exit_code"] != 0 || !strings.HasPrefix(out, exe) || !strings.Contains(out, "PASS") {
		t.Fatalf("shell did not run itself: %s", res.Content)
	}
	if os.Getenv("CELESTE") != "older-build" || os.Getenv("PATH") != originalPath {
		t.Fatal("changed the host environment")
	}
}

func TestBashToolBuildSelectionWithOlderCLIOnPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX scripts")
	}
	bin, old, workspace := t.TempDir(), t.TempDir(), t.TempDir()
	exe := filepath.Join(bin, "cli ' $() ; test")
	for p, content := range map[string]string{
		exe:                                      `printf 'active %s\n' "$1"; exit 17`,
		filepath.Join(bin, "sibling"):            "echo shadow",
		filepath.Join(old, "sibling"):            "echo original",
		filepath.Join(old, "celeste"):            "echo outdated",
		filepath.Join(workspace, "scenarios.sh"): `"$CELESTE" scenario`,
	} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+content+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, dialect := range []string{"bash", "zsh", "sh"} {
		t.Run(dialect, func(t *testing.T) {
			shell := shellrun.Discover(workspace, "", dialect)
			if !shell.Ready() {
				t.Skip("interpreter unavailable")
			}
			o := ShellOptions{
				Dir: workspace, Shell: shell, CelesteExecutable: exe, PipelineErrors: true,
				Env:     []string{"PATH=" + old, "CELESTE=outdated"},
				Command: "sibling; ./scenarios.sh; celeste version",
			}
			got := RunShell(t.Context(), o)
			if got.ExitCode != 17 || got.Output != "original\nactive scenario\nactive version\n" {
				t.Fatalf("unexpected binding: %+v", got)
			}
			o.CelesteExecutable = ""
			o.Command = "celeste version"
			got = RunShell(t.Context(), o)
			if got.ExitCode != 0 || got.Output != "outdated\n" {
				t.Fatalf("unbound command changed: %+v", got)
			}
		})
	}
}
