package builtin

import (
	"context"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
)

// ShellOptions is one model-chosen shell command for RunShell.
type ShellOptions = shellrun.Options

// ShellResult is what RunShell observed.
type ShellResult = shellrun.Result

// Complement the existing POSIX checks for common destructive Windows
// operations. This is a guardrail, not a substitute for OS isolation.
var unsafePowerShell = regexp.MustCompile(`(?i)\b(?:format-volume|clear-disk|initialize-disk|remove-partition|diskpart|new-localuser|remove-localuser|add-localgroupmember|set-executionpolicy|set-mppreference|start-service|restart-service|new-service|new-netfirewallrule|set-netfirewallprofile|runas(?:\.exe)?)\b|-(?:verb\s+runas|infile)\b`)
var recursivePowerShellDelete = regexp.MustCompile(`(?i)\b(?:remove-item|del|erase|rd|rm|rmdir|ri)\b[^;\r\n|]*-rec(?:urse)?\b`)

// RunShell runs one model-chosen shell command (ruling 1): the denylist
// first, then shellrun.Run (own process group, killed whole on timeout,
// bounded pipe wait, output cap). User-authored commands (custom tools,
// --verify-cmd) are trusted input and call shellrun.Run directly.
func RunShell(ctx context.Context, o ShellOptions) ShellResult {
	if reason := checkDangerousCommand(o.Command); reason != "" {
		return ShellResult{Blocked: reason, ExitCode: -1}
	}
	if len(o.Args) == 0 && o.Shell.State == "" {
		o.Shell = shellrun.Discover(o.Dir, "", "")
	}
	if o.Shell.PowerShell() && (unsafePowerShell.MatchString(o.Command) || recursivePowerShellDelete.MatchString(o.Command)) {
		return ShellResult{Blocked: "PowerShell system changes, elevation, file uploads and recursive deletion are not permitted", ExitCode: -1}
	}
	if o.MaxOutput <= 0 {
		o.MaxOutput = maxCommandOutput
	}
	o.Env = modelShellEnv(o.Env)
	return shellrun.Run(ctx, o)
}

// modelShellDroppedEnv names credential variables model-chosen commands do
// not inherit. GOOGLE_APPLICATION_CREDENTIALS points at a service account
// key the model could read and send anywhere (Aikido 806869839).
var modelShellDroppedEnv = []string{"GOOGLE_APPLICATION_CREDENTIALS"}

// modelShellEnv is env (nil: this process's environment) without
// modelShellDroppedEnv.
func modelShellEnv(env []string) []string {
	if env == nil {
		env = os.Environ()
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		// EqualFold: Windows variable names are case-insensitive.
		if !slices.ContainsFunc(modelShellDroppedEnv, func(d string) bool { return strings.EqualFold(d, name) }) {
			out = append(out, kv)
		}
	}
	return out
}
