package shellrun

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/pathutil"
)

// Selection pins a single interpreter. Only the public description may
// cross a protocol boundary. A restored session must resolve its own path.
type Selection struct {
	State      string `json:"state"`
	Dialect    string `json:"dialect,omitempty"`
	Version    string `json:"version,omitempty"`
	Source     string `json:"source"`
	Cached     bool   `json:"cached"`
	Executable string `json:"executable,omitempty"`
	cacheDir   string
	ElapsedMS  int64  `json:"elapsed_ms,omitempty"`
	TimeoutMS  int64  `json:"timeout_ms,omitempty"`
	Path       string `json:"-"`
	pinned     os.FileInfo
}

func (s Selection) PowerShell() bool { return s.Dialect == "pwsh" || s.Dialect == "powershell" }
func (s Selection) Ready() bool      { return s.State == "ready" }
func (s Selection) Label() string {
	switch s.State {
	case "checking":
		return "Checking shell…"
	case "timeout":
		return s.Dialect + " startup timed out"
	case "disabled":
		return "Shell disabled"
	}
	if !s.Ready() {
		return "Shell unavailable"
	}
	return strings.TrimSpace(s.Dialect+" "+s.Version) + " · " + s.Source
}
func (s Selection) Warning() string {
	if s.State == "timeout" {
		return fmt.Sprintf("Found %s but its startup check timed out after %d ms (limit %d ms). File tools still work. Retry /shell refresh or increase CELESTE_SHELL_PROBE_TIMEOUT.", s.Dialect, s.ElapsedMS, s.TimeoutMS)
	}
	if s.State != "unavailable" {
		return ""
	}
	reason := "No supported shell found."
	if s.Source != "auto" {
		reason = "Selected shell is unavailable."
	}
	return reason + " Commands and shell checks are unavailable. File tools still work. See /shell or restart with --shell auto."
}

func order(host, login string) []string {
	if host == "windows" {
		return []string{"pwsh", "powershell", "bash"}
	}
	list := []string{"bash", "sh", "zsh"}
	if host == "darwin" {
		list = []string{"zsh", "bash", "sh"}
	}
	if filepath.IsAbs(login) && slices.Contains(list, filepath.Base(login)) {
		list = append([]string{login}, list...)
	}
	return list
}

func candidates(name string) []string {
	if filepath.IsAbs(name) {
		return []string{name}
	}
	var paths []string
	if runtime.GOOS == "windows" {
		name += ".exe"
		root, programs := os.Getenv("SystemRoot"), os.Getenv("ProgramFiles")
		switch name {
		case "pwsh.exe":
			paths = append(paths, filepath.Join(programs, "PowerShell", "7", name))
		case "powershell.exe":
			paths = append(paths, filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", name))
		case "bash.exe":
			// Git for Windows often exposes only its cmd directory.
			// Respect a restricted PATH and never substitute the WSL stub.
			for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
				if strings.EqualFold(filepath.Clean(dir), filepath.Join(programs, "Git", "cmd")) || strings.EqualFold(filepath.Clean(dir), filepath.Join(programs, "Git", "bin")) {
					paths = append(paths, filepath.Join(programs, "Git", "bin", name))
					break
				}
			}
		}
	} else {
		for _, dir := range []string{"/bin", "/usr/bin", "/opt/homebrew/bin", "/usr/local/bin"} {
			paths = append(paths, filepath.Join(dir, name))
		}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.IsAbs(dir) {
			paths = append(paths, filepath.Join(dir, name))
		}
	}
	return paths
}

func outside(workspace, path string) bool {
	root, err := filepath.Abs(workspace)
	if err != nil {
		return false
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	// Different Windows volumes cannot contain each other.
	if !strings.EqualFold(filepath.VolumeName(root), filepath.VolumeName(path)) {
		return true
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && !filepath.IsLocal(rel)
}

func (s Selection) valid(workspace string) bool {
	if !s.Ready() || s.pinned == nil || !outside(workspace, s.Path) {
		return false
	}
	fi, err := os.Stat(s.Path)
	return err == nil && sameExecutable(fi, s.pinned)
}

// Discover accepts a supported name or an absolute path, never a command
// line. Resolve both sides before testing containment, including symlinks.
func Discover(workspace, configured, override string) Selection {
	return DiscoverContext(context.Background(), workspace, configured, override)
}

// DiscoverContext lets interactive clients cancel discovery on shutdown.
func DiscoverContext(parent context.Context, workspace, configured, override string) Selection {
	timeout := probeTimeout(runtime.GOOS)
	ctx, cancel := context.WithTimeout(parent, discoveryBudget(timeout))
	defer cancel()
	return discover(ctx, workspace, configured, override, timeout, false)
}

// Choices shares one probe budget across all supported dialects.
func Choices(workspace string) []Selection {
	choices, _ := ProbeChoices(workspace, false)
	return choices
}

// ProbeChoices returns only selectable interpreters. Explicit refresh skips
// cached successes. A timeout is useful even when another shell is ready.
func ProbeChoices(workspace string, refresh bool) ([]Selection, string) {
	timeout := probeTimeout(runtime.GOOS)
	ctx, cancel := context.WithTimeout(context.Background(), discoveryBudget(timeout))
	defer cancel()
	var choices []Selection
	var warning string
	for _, d := range order(runtime.GOOS, "") {
		if s := discover(ctx, workspace, d, "", timeout, refresh); s.Ready() {
			s.Source = "session"
			choices = append(choices, s)
		} else if s.State == "timeout" && warning == "" {
			warning = s.Label() + " · press r to retry"
		}
	}
	return choices, warning
}

func (s Selection) Pinned(workspace string) bool { return s.valid(workspace) }

func discover(ctx context.Context, workspace, configured, override string, timeout time.Duration, refresh bool) Selection {
	requested, source := configured, "config"
	if override != "" {
		requested, source = override, "flag"
	}
	list := order(runtime.GOOS, os.Getenv("SHELL"))
	if requested == "" || requested == "auto" {
		source = "auto"
	} else if requested == "none" {
		return Selection{State: "disabled", Source: source}
	} else {
		list = []string{requested}
	}
	result := Selection{State: "unavailable", Source: source}
	seen := map[string]bool{}
	for _, name := range list {
		dialect := name
		if filepath.IsAbs(name) {
			dialect = filepath.Base(name)
		}
		if runtime.GOOS == "windows" {
			dialect = strings.TrimSuffix(strings.ToLower(dialect), ".exe")
		}
		if !slices.Contains(order(runtime.GOOS, ""), dialect) {
			continue
		}
		if !filepath.IsAbs(name) {
			name = dialect
		}
		for _, candidate := range candidates(name) {
			if ctx.Err() != nil {
				return result
			}
			if !filepath.IsAbs(candidate) {
				continue
			}
			path, err := filepath.EvalSymlinks(candidate)
			if err != nil || seen[path] || !outside(workspace, path) {
				continue
			}
			seen[path] = true
			if runtime.GOOS == "windows" {
				// System32 bash launches WSL. Git's GUI launcher is not a shell.
				if !strings.EqualFold(filepath.Base(path), dialect+".exe") || (dialect == "bash" && slices.Contains([]string{"system32", "syswow64", "sysnative", "windowsapps"}, strings.ToLower(filepath.Base(filepath.Dir(path))))) {
					continue
				}
			}
			fi, err := pathutil.StatIdentity(path)
			if err != nil || !fi.Mode().IsRegular() || (runtime.GOOS != "windows" && (fi.Mode()&0111 == 0 || fi.Mode()&0002 != 0)) {
				continue
			}
			s := Selection{Path: path, State: "ready", Dialect: dialect, Source: source, pinned: fi}
			if s.cachedProbe(ctx, timeout, refresh) {
				return s
			}
			// A slow preferred Windows interpreter must not silently
			// change the command language for this session.
			if s.State == "timeout" && runtime.GOOS == "windows" {
				return s
			}
			if s.State == "timeout" && result.State != "timeout" {
				result = s
			}
		}
	}
	return result
}

// Windows PowerShell normally prefixes Write-Error with the entire outer
// script. Print the original error message and user location instead. Parse
// failures carry their own extent, even before the script can start.
const powerShellRunner = `$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$ErrorActionPreference = 'Stop'
try {
    %s& ([scriptblock]::Create([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('%s'))))
} catch {
    $line = $_.InvocationInfo.ScriptLineNumber
    $detail = $_.Exception.Message
    if ($_.Exception.InnerException -is [System.Management.Automation.ParseException]) {
        $problem = $_.Exception.InnerException.Errors[0]
        $line = $problem.Extent.StartLineNumber
        $detail = 'ParserError ' + $problem.ErrorId + ' ' + $problem.Message
    } elseif ($_.ScriptStackTrace -match '^[^\r\n]*?([0-9]+)\s*(?:\r?\n|$)') {
        $line = $Matches[1]
    }
    $line = [Math]::Min([int]$line, %d)
    [Console]::Error.WriteLine(('Line {0}: {1}' -f $line, $detail))
    exit 1
}`

func (s Selection) argv(script string, bindCeleste bool) []string {
	// Bind just this command in the outer shell. Keep paths in the child
	// environment so spaces and metacharacters cannot become shell code.
	// PowerShell needs the alias outside the user block to preserve line
	// numbers, native exit status and scripts starting with param or using.
	var setup string
	if bindCeleste {
		switch s.Dialect {
		case "pwsh", "powershell":
			setup = "Set-Alias -Name celeste -Value $env:CELESTE -Scope Local; "
		case "bash":
			setup = `hash -p "$CELESTE" celeste; `
		case "zsh":
			setup = `hash "celeste=$CELESTE"; `
		default:
			setup = `celeste() { "$CELESTE" "$@"; }; `
		}
	}
	switch s.Dialect {
	case "pwsh", "powershell":
		// Keep -Command for plain 5.1 diagnostics, with the user block
		// parsed independently so line numbers start at one. Only the
		// literal payload is encoded, never the host command or stdin.
		payload := base64.StdEncoding.EncodeToString([]byte(script + "\nif (-not $?) { if ($LASTEXITCODE) { exit $LASTEXITCODE }; exit 1 }"))
		return []string{s.Path, "-NoLogo", "-NoProfile", "-NonInteractive", "-OutputFormat", "Text", "-Command", fmt.Sprintf(powerShellRunner, setup, payload, 1+strings.Count(script, "\n"))}
	case "zsh":
		return []string{s.Path, "-f", "-c", setup + script}
	case "bash":
		return []string{s.Path, "--noprofile", "--norc", "-c", setup + script}
	default:
		return []string{s.Path, "-c", setup + script}
	}
}

func (s *Selection) probe(ctx context.Context, timeout time.Duration) bool {
	script := "printf celeste-ok"
	switch s.Dialect {
	case "bash":
		script = "printf 'celeste-ok:%s' \"$BASH_VERSION\""
	case "zsh":
		script = "printf 'celeste-ok:%s' \"$ZSH_VERSION\""
	case "pwsh", "powershell":
		script = "[Console]::Write('celeste-ok:' + $PSVersionTable.PSVersion.ToString())"
	}
	env := []string{"PATH=/usr/bin:/bin"}
	if runtime.GOOS == "windows" {
		env = []string{"PATH=" + filepath.Dir(s.Path) + ";" + filepath.Join(os.Getenv("SystemRoot"), "System32")}
		for _, k := range []string{"SystemRoot", "WINDIR", "TEMP", "TMP", "USERPROFILE", "LOCALAPPDATA", "ProgramFiles"} {
			if v := os.Getenv(k); v != "" {
				env = append(env, k+"="+v)
			}
		}
	}
	start := time.Now()
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, deadline.Sub(start))
	}
	if timeout <= 0 {
		return false
	}
	r := run(ctx, Options{Args: s.argv(script, false), Dir: filepath.Dir(s.Path), Env: env, Timeout: timeout, MaxOutput: 256}, probeStdout)
	if r.TimedOut || errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(r.Err, context.DeadlineExceeded) {
		s.State = "timeout"
		s.Executable = filepath.Base(s.Path)
		s.ElapsedMS = max(1, time.Since(start).Milliseconds())
		s.TimeoutMS = max(1, timeout.Milliseconds())
		s.pinned = nil
		return false
	}
	if r.Err != nil || r.ExitCode != 0 || r.Truncated || ctx.Err() != nil {
		return false
	}
	marker, v, _ := strings.Cut(strings.TrimSpace(r.Output), ":")
	if marker != "celeste-ok" {
		return false
	}
	if s.Dialect == "sh" {
		return true
	}
	for _, ch := range v {
		if (ch < '0' || ch > '9') && ch != '.' {
			break
		}
		s.Version += string(ch)
	}
	if s.PowerShell() {
		return supportedPowerShell(s.Dialect, s.Version)
	}
	return s.Version != ""
}

func supportedPowerShell(dialect, version string) bool {
	var major, minor int
	if _, err := fmt.Sscanf(version, "%d.%d", &major, &minor); err != nil {
		return false
	}
	if dialect == "pwsh" {
		return major >= 7
	}
	return major == 5 && minor >= 1
}

var ErrUnavailable = errors.New("shell_unavailable: the selected shell cannot run in this workspace")
