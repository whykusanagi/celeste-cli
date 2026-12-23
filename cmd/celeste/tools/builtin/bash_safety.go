package builtin

import (
	"path"
	"regexp"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellparse"
)

// destructivePatterns: raw disk access, recursive deletes of system paths
// and disk formatting. Compiled once (ruling 3).
var destructivePatterns = []struct {
	pattern *regexp.Regexp
	reason  string
}{
	// dd — raw disk/device access
	{regexp.MustCompile(`\bdd\s+.*(?:if=|of=)/dev/`), "dd with device paths is not permitted"},
	{regexp.MustCompile(`\bdd\s+.*of=/`), "dd writing to absolute paths is not permitted"},

	// rm -rf / or dangerous recursive deletes
	{regexp.MustCompile(`\brm\s+-[a-zA-Z]*r[a-zA-Z]*f[a-zA-Z]*\s+/[^.]`), "recursive rm on system paths is not permitted"},
	{regexp.MustCompile(`\brm\s+-[a-zA-Z]*f[a-zA-Z]*r[a-zA-Z]*\s+/[^.]`), "recursive rm on system paths is not permitted"},
	{regexp.MustCompile(`\brm\s+-rf\s+/$`), "rm -rf / is not permitted"},
	{regexp.MustCompile(`\brm\s+-rf\s+/\s`), "rm -rf / is not permitted"},

	// mkfs, fdisk, parted — disk formatting
	{regexp.MustCompile(`\b(?:mkfs|fdisk|parted|wipefs|sgdisk|gdisk)\b`), "disk formatting tools are not permitted"},

	// Direct device access
	{regexp.MustCompile(`(?:>|>>)\s*/dev/(?:sd|nvme|disk|hd|vd)`), "direct device writes are not permitted"},
}

// exfilPatterns: commands that could send local data to another host.
var exfilPatterns = []struct {
	pattern *regexp.Regexp
	reason  string
}{
	// curl/wget POSTing local files
	{regexp.MustCompile(`\bcurl\b.*(?:-d\s*@|-F\s*file=@|--data-binary\s*@|--upload-file)`), "uploading local files via curl is not permitted"},
	{regexp.MustCompile(`\bwget\b.*--post-file`), "uploading local files via wget is not permitted"},

	// nc/ncat/netcat sending data
	{regexp.MustCompile(`\b(?:nc|ncat|netcat)\b.*(?:<|/dev/)`), "piping data through netcat is not permitted"},

	// scp/rsync to remote (only block outbound, allow inbound)
	{regexp.MustCompile(`\bscp\b.*\s\S+:`), "scp to remote hosts is not permitted"},
}

// systemMods: changes to system configuration, services, kernel and users.
var systemMods = []struct {
	pattern *regexp.Regexp
	reason  string
}{
	// Modifying system configs
	{regexp.MustCompile(`(?:>|>>)\s*/etc/`), "writing to /etc/ is not permitted"},
	{regexp.MustCompile(`\btee\b.*\s/etc/`), "writing to /etc/ is not permitted"},

	// Cron manipulation
	{regexp.MustCompile(`\bcrontab\s+-[er]`), "crontab modification is not permitted"},

	// Service management (could start malicious services)
	{regexp.MustCompile(`\b(?:systemctl|launchctl)\s+(?:enable|start|restart)\b`), "starting system services is not permitted"},

	// Kernel module loading
	{regexp.MustCompile(`\b(?:insmod|modprobe|rmmod)\b`), "kernel module operations are not permitted"},

	// iptables/firewall
	{regexp.MustCompile(`\b(?:iptables|nft|pfctl)\b`), "firewall modification is not permitted"},

	// User management
	{regexp.MustCompile(`\b(?:useradd|userdel|usermod|groupadd|adduser|deluser|chpasswd|passwd)\b`), "user management is not permitted"},
}

// privilegeCommands run a command as another user.
var privilegeCommands = map[string]bool{"sudo": true, "su": true, "doas": true, "pkexec": true}

const privilegeReason = "privilege escalation (sudo/su/doas) is not permitted"

// privilegeWord reports a word (quotes removed) that runs one of
// privilegeCommands: the bare name, \-escaped or not, or an absolute path
// to it (/usr/bin/sudo). A relative path (feature/su) is an argument.
func privilegeWord(w string) bool {
	w = strings.TrimLeft(w, `\`)
	return privilegeCommands[w] || strings.HasPrefix(w, "/") && privilegeCommands[path.Base(w)]
}

// privilegeWrappers run the command their arguments name, each with the
// options among those arguments that take the next word as their value.
// After one, the command word follows its options (and, for env, its
// NAME=value assignments; for timeout, the duration).
var privilegeWrappers = map[string]map[string]bool{
	"env":        {"-u": true, "--unset": true, "-C": true, "--chdir": true},
	"command":    {},
	"builtin":    {},
	"exec":       {"-a": true},
	"nice":       {"-n": true, "--adjustment": true},
	"nohup":      {},
	"time":       {"-f": true, "--format": true, "-o": true, "--output": true},
	"timeout":    {"-s": true, "--signal": true, "-k": true, "--kill-after": true},
	"xargs":      {"-I": true, "-n": true, "--max-args": true, "-P": true, "--max-procs": true, "-L": true, "--max-lines": true, "-s": true, "--max-chars": true, "-d": true, "--delimiter": true, "-E": true, "-a": true, "--arg-file": true},
	"stdbuf":     {"-i": true, "--input": true, "-o": true, "--output": true, "-e": true, "--error": true},
	"setsid":     {},
	"ionice":     {"-c": true, "--class": true, "-n": true, "--classdata": true, "-p": true, "--pid": true},
	"chrt":       {},
	"caffeinate": {"-t": true, "-w": true},
}

// findExec are find's actions whose next word is a command.
var findExec = map[string]bool{"-exec": true, "-execdir": true, "-ok": true, "-okdir": true}

// privilegeCommand reports whether a simple command (a word list, quotes
// removed) runs one of privilegeCommands: as its command word, after
// leading assignments and redirections, after a wrapper that runs its
// arguments (env, nohup, timeout 5, xargs, ...), or as find's -exec
// command. A word that is only an argument (grep "sudo" scripts/) is not.
func privilegeCommand(words []string) bool {
	for i := 0; i < len(words); {
		w := words[i]
		if privilegeWord(w) {
			return true
		}
		switch {
		case shellparse.IsRedirect(w):
			i++
			if shellparse.RedirectTakesNext(w) {
				i++
			}
			continue
		case strings.Contains(w, "=") && !strings.HasPrefix(w, "-"):
			i++ // an assignment before the command
			continue
		}
		name := shellparse.CommandName(w)
		if name == "find" {
			for k := i + 1; k+1 < len(words); k++ {
				if findExec[words[k]] && privilegeCommand(words[k+1:]) {
					return true
				}
			}
			return false
		}
		valued, ok := privilegeWrappers[name]
		if !ok {
			return false
		}
		i++
		for i < len(words) {
			a := words[i]
			switch {
			case a == "--":
				i++
			case strings.HasPrefix(a, "-") && len(a) > 1:
				i++
				if valued[a] && i < len(words) {
					if privilegeWord(words[i]) {
						return true
					}
					i++
				}
				continue
			case name == "env" && strings.Contains(a, "="):
				i++
				continue
			}
			break
		}
		if name == "timeout" && i < len(words) {
			if privilegeWord(words[i]) {
				return true
			}
			i++ // the duration
		}
	}
	return false
}

// forkLoopPattern: a fork in an endless loop.
var forkLoopPattern = regexp.MustCompile(`\bfork\b.*\bwhile\b.*\btrue\b`)

// shellFunction matches a function definition, name() { body } or
// function name { body }, capturing the name and the body up to the first }.
var shellFunction = regexp.MustCompile(`(?:\bfunction\s+([^\s(){};|&]+)\s*(?:\(\s*\))?|([^\s(){};|&]+)\s*\(\s*\))\s*\{([^}]*)\}`)

// recursiveForkFunction reports a function that calls itself and pipes or
// backgrounds: the shape of every fork bomb, whatever it is named (Aikido
// 806869378 -- the literal :(){ :|:& };: check missed f(){ f|f& };f).
// Best-effort, like the rest of this file.
func recursiveForkFunction(command string) bool {
	for _, m := range shellFunction.FindAllStringSubmatch(command, -1) {
		name, body := m[1]+m[2], m[3]
		if !strings.ContainsAny(body, "|&") {
			continue
		}
		for _, w := range strings.FieldsFunc(body, func(r rune) bool {
			return strings.ContainsRune(" \t\n;|&()<>", r)
		}) {
			if w == name {
				return true
			}
		}
	}
	return false
}

// checkDangerousCommand inspects a shell command for dangerous patterns.
// Returns a human-readable rejection reason, or "" if the command is safe.
func checkDangerousCommand(command string) string {
	lower := strings.ToLower(command)
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return ""
	}

	// === PRIVILEGE ESCALATION ===
	// Block an unquoted sudo/su word anywhere in the command, not just as
	// the first word (sudo X, command sudo X), and, read as a shell reads
	// it (quotes and escapes removed, nested sh -c, eval and $( ) walked),
	// one in a command position: sud''o X, "sudo" X, /usr/bin/sudo X,
	// env sudo X, bash -c "sudo X". A quoted argument that only names one
	// (grep -rn "sudo" scripts/, git commit -m 'su') is not refused.
	for _, f := range fields {
		if privilegeCommands[f] {
			return privilegeReason
		}
	}
	if shellparse.Walk(command, privilegeCommand) == shellparse.Found {
		return privilegeReason
	}

	// === DESTRUCTIVE FILESYSTEM ===
	for _, p := range destructivePatterns {
		if p.pattern.MatchString(command) {
			return p.reason
		}
	}
	// The regexes above stay as a backstop; this reads the command as a
	// shell does, so quoting, \rm, split or long flags, flags after the
	// path, ~ and $HOME, and nested sh -c / eval / $( ) do not slip past.
	switch shellparse.DestructiveRm(command) {
	case shellparse.Found:
		return "recursive rm on system or home paths is not permitted"
	case shellparse.TooDeep:
		return "command nesting too deep to check is not permitted"
	}

	// === SENSITIVE FILE ACCESS ===
	sensitiveFiles := []string{
		"/etc/shadow", "/etc/passwd", "/etc/sudoers",
		"/etc/master.passwd", // macOS
		".ssh/id_", ".ssh/authorized_keys",
		".gnupg/", ".aws/credentials",
		".kube/config",
	}
	for _, f := range sensitiveFiles {
		if strings.Contains(lower, f) {
			return "access to " + f + " is not permitted"
		}
	}

	// === NETWORK EXFILTRATION ===
	// Block commands that could exfiltrate data to external servers.
	// Only block when combined with pipe/redirect patterns that suggest data theft.
	for _, p := range exfilPatterns {
		if p.pattern.MatchString(command) {
			return p.reason
		}
	}

	// === SYSTEM MODIFICATION ===
	for _, p := range systemMods {
		if p.pattern.MatchString(command) {
			return p.reason
		}
	}

	// === FORK BOMBS / RESOURCE EXHAUSTION ===
	if strings.Contains(command, ":(){ :|:& };:") ||
		strings.Contains(command, "./$0|./$0&") ||
		forkLoopPattern.MatchString(lower) ||
		recursiveForkFunction(command) {
		return "fork bombs are not permitted"
	}

	return ""
}
