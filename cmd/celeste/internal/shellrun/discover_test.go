package shellrun

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestShellOrder(t *testing.T) {
	for _, c := range []struct {
		host, hint string
		want       []string
	}{
		{"windows", "", []string{"pwsh", "powershell", "bash"}},
		{"darwin", "", []string{"zsh", "bash", "sh"}},
		{"linux", "fish", []string{"bash", "sh", "zsh"}},
	} {
		if got := order(c.host, c.hint); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v", c.host, got)
		}
	}
}

func TestShellDiscoveryAndPinning(t *testing.T) {
	ws := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Skip("Unix symlinks and login hints")
	}
	t.Setenv("SHELL", "/bin/bash")
	s := Discover(ws, "", "")
	if !s.Ready() || s.Dialect != "bash" || s.Source != "auto" {
		t.Fatalf("%+v", s)
	}
	if got := Discover(ws, "sh", ""); got.Dialect != "sh" || got.Source != "config" {
		t.Fatal(got)
	}
	if got := Discover(ws, "sh", "auto"); got.Dialect != "bash" {
		t.Fatal(got)
	}
	if got := Discover(ws, "bash", "sh"); got.Dialect != "sh" || got.Source != "flag" {
		t.Fatal(got)
	}
	data, _ := json.Marshal(s)
	if strings.Contains(string(data), s.Path) {
		t.Fatal("private path in JSON")
	}
	t.Setenv("PATH", ws)
	t.Setenv("SHELL", "/bin/sh")
	r := Run(context.Background(), Options{Dir: ws, Shell: s, Command: "printf '%s' \"$BASH_VERSION\""})
	if r.ExitCode != 0 || !strings.HasPrefix(r.Output, s.Version) {
		t.Fatalf("%+v", r)
	}
	marker := filepath.Join(ws, "invoked")
	unsafe := filepath.Join(ws, "bash")
	if err := os.WriteFile(unsafe, []byte("#!/bin/sh\n: > '"+marker+"'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "bash")
	if err := os.Symlink(unsafe, link); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{unsafe, link, "bash -c", "./bash", "nonexistent"} {
		disabled := Discover(ws, "", name)
		r = Run(context.Background(), Options{Dir: ws, Shell: disabled, Command: "echo fail"})
		if disabled.Ready() || !errors.Is(r.Err, ErrUnavailable) {
			t.Fatal(name, r)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("probed a workspace executable")
	}
}

func TestShellWindowsNoGit(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	t.Setenv("PATH", filepath.Join(os.Getenv("SystemRoot"), "System32"))
	ws := filepath.Join(t.TempDir(), "a project 日本語")
	if err := os.Mkdir(ws, 0700); err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(ws)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"auto", "powershell"} {
		s := Discover(ws, "", name)
		if !s.Ready() || !s.PowerShell() {
			t.Fatal(s)
		}
		r := Run(context.Background(), Options{Dir: ws, Shell: s, Command: "[Console]::Write((Get-Location).Path); exit 4"})
		if r.ExitCode != 4 || r.Err != nil || r.TimedOut || r.Truncated {
			t.Fatalf("%+v", r)
		}
		// Get-Location expands 8.3 aliases in TEMP (e.g. RUNNER~1). Require
		// the same directory and exact Unicode leaf, even with a long prefix.
		got, err := os.Stat(r.Output)
		if err != nil || !os.SameFile(want, got) || filepath.Base(r.Output) != filepath.Base(ws) {
			t.Fatalf("%s returned %q, want directory %q: %v", s.Dialect, r.Output, ws, err)
		}
		if name == "powershell" || s.Dialect == "pwsh" {
			checkPowerShellOutput(t, s, ws)
		}
	}
}

// Exercise the same script on non-Windows builders when an explicit
// PowerShell 7 test binary is available. Production discovery stays OS-specific.
func TestShellPowerShellHost(t *testing.T) {
	path := os.Getenv("CELESTE_TEST_PWSH")
	if path == "" {
		t.Skip("set CELESTE_TEST_PWSH to an absolute pwsh path")
	}
	fi, err := os.Stat(path)
	if err != nil || !filepath.IsAbs(path) {
		t.Fatalf("invalid PowerShell test path %q: %v", path, err)
	}
	s := Selection{State: "ready", Dialect: "pwsh", Path: path, pinned: fi}
	if !s.probe(t.Context(), probeTimeout(runtime.GOOS)) {
		t.Fatal("pwsh discovery failed")
	}
	checkPowerShellOutput(t, s, t.TempDir())
}

func checkPowerShellOutput(t *testing.T, s Selection, ws string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(ws, "celeste-fixture.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		command, want string
		code          int
	}{
		{"Write-Output hello", "hello\n", 0},
		{"Write-Output \"a b\"; Write-Output (\"x=\" + 1)", "a b\nx=1\n", 0},
		{"$name = '日本語 🐡'\n[Console]::Write(\"$name & 'quotes' C:\\two words\\\")", "日本語 🐡 & 'quotes' C:\\two words\\", 0},
		{"Write-Progress -Activity 'probe' -Status 'running'\nGet-ChildItem -Name -Filter celeste-fixture.txt", "celeste-fixture.txt\n", 0},
		{"[Console]::Write('日本語 🐡')\n[Console]::Write(' #< CLIXML <Objs>')", "日本語 🐡 #< CLIXML <Objs>", 0},
		{"[Console]::Error.WriteLine('boom'); exit 3", "boom\n", 3},
	} {
		r := Run(t.Context(), Options{Dir: ws, Shell: s, Command: tc.command})
		if r.Err != nil || r.ExitCode != tc.code || r.Truncated || r.TimedOut || strings.ReplaceAll(r.Output, "\r\n", "\n") != tc.want {
			t.Errorf("%s %q: %+v", s.Dialect, tc.command, r)
		}
	}
	for _, tc := range []struct{ command, want string }{
		{"Write-Error boom", "boom"},
		{"\nWrite-Error boom", "boom"},
		{"throw 'kaboom'", "kaboom"},
		{"Get-CelesteMissingCommand", "Get-CelesteMissingCommand"},
		{"if () {}", "ParserError"},
		{"if (", "ParserError"},
	} {
		r := Run(t.Context(), Options{Dir: ws, Shell: s, Command: tc.command})
		line := "Line 1: "
		if strings.HasPrefix(tc.command, "\n") {
			line = "Line 2: "
		}
		if r.Err != nil || r.ExitCode != 1 || r.Truncated || r.TimedOut || !strings.HasPrefix(r.Output, line) || strings.Contains(r.Output, "$ProgressPreference") || !strings.Contains(r.Output, tc.want) || strings.Contains(r.Output, "#< CLIXML") || strings.Contains(r.Output, "<Objs") {
			t.Errorf("%s error stream for %q: %+v", s.Dialect, tc.command, r)
		}
	}
}

func TestShellProbeIgnoresStderrOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX stub for PowerShell host")
	}
	path := filepath.Join(t.TempDir(), "pwsh")
	for _, tc := range []struct {
		body  string
		ready bool
	}{
		{"printf '#< CLIXML\\n%0350d' 0 >&2; printf celeste-ok:7.5", true},
		{"printf celeste-ok:7.5 >&2", false},
		{"printf celeste-ok:7.5; exit 1", false},
		{"printf 'celeste-ok:7.5%0350d' 0", false},
	} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+tc.body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		s := Selection{Dialect: "pwsh", Path: path}
		if s.probe(t.Context(), probeTimeout(runtime.GOOS)) != tc.ready {
			t.Errorf("unexpected discovery result for %s", tc.body)
		}
	}
}

func TestShellDisabledLeavesDirectCommandsAlone(t *testing.T) {
	ws := t.TempDir()
	s := Discover(ws, "", "none")
	if s.Warning() != "" || s.State != "disabled" {
		t.Fatal(s)
	}
	r := Run(context.Background(), Options{Dir: ws, Shell: s, Args: []string{os.Args[0], "-test.run=^$"}})
	if r.ExitCode != 0 {
		t.Fatal(r)
	}
}

func TestShellPowerShellArgv(t *testing.T) {
	const command = "Write-Output '日本語 🐡'\nWrite-Output \"$PWD\""
	for _, dialect := range []string{"pwsh", "powershell"} {
		shell := Selection{Path: `C:\Program Files\PowerShell\7\` + dialect + ".exe", Dialect: dialect}
		args := shell.argv(command, false)
		if len(args) != 8 || !reflect.DeepEqual(args[:7], []string{shell.Path, "-NoLogo", "-NoProfile", "-NonInteractive", "-OutputFormat", "Text", "-Command"}) {
			t.Fatal("expected a single -Command script with explicit text output")
		}
		script := args[7]
		if !strings.HasPrefix(script, "$ProgressPreference = 'SilentlyContinue'\n") || !strings.Contains(script, base64.StdEncoding.EncodeToString([]byte(command+"\nif (-not $?) { if ($LASTEXITCODE) { exit $LASTEXITCODE }; exit 1 }"))) {
			t.Fatal("script changed during argument construction")
		}
		bound := shell.argv(command, true)[7]
		if bound == script || strings.Replace(bound, "Set-Alias -Name celeste -Value $env:CELESTE -Scope Local; ", "", 1) != script {
			t.Fatal("active build must be bound outside the unchanged user payload")
		}
	}
}
