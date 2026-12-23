package permissions

import (
	"path/filepath"
	"regexp"
	"strings"
)

// protectedFragments are spellings of the files a shell command must never
// name: the user's global hooks (trusted without approval) and the hook
// trust store. A command that could rewrite them could grant hooks to
// itself (2.0 F0).
//
// This is best-effort defence in depth for bash's `command` argument only
// (see checker.go's Step 0): a substring match on unparsed shell text
// cannot catch every spelling a shell would still expand to the same file
// (`..`, quoting, indirection) -- it is not the trust boundary. The real,
// exact enforcement for file tools (write_file, patch_file, splice_file) is
// tools/builtin's resolvePath, which resolves the actual path being
// written.
func protectedFragments(home string) []string {
	var out []string
	for _, rel := range []string{".celeste/hooks.json", ".celeste/grimoire.md", ".celeste/trusted.json"} {
		out = append(out, "~/"+rel, "$HOME/"+rel, "${HOME}/"+rel)
		if home != "" {
			out = append(out, filepath.ToSlash(filepath.Join(home, filepath.FromSlash(rel))))
		}
	}
	return append(out, ".celeste/trusted.json")
}

// commandNamesProtectedFile reports the first protected spelling found in
// cmd (a bash tool's `command` argument): literally, or reached through the
// ~/.celeste directory (see reachesProtectedFile).
func commandNamesProtectedFile(cmd string, fragments []string) (string, bool) {
	s := filepath.ToSlash(cmd)
	for _, f := range fragments {
		if containsProtectedFragment(s, f) {
			return f, true
		}
	}
	return reachesProtectedFile(s, fragments)
}

// protectedBases are the protected files' names, as a command that has
// already reached ~/.celeste (cd, or a path through it) would spell them.
var protectedBases = []string{"hooks.json", "grimoire.md", "trusted.json"}

// cdCommand matches a cd at the start of a simple command.
var cdCommand = regexp.MustCompile(`(^|[;&|(\s])cd(\s|$)`)

// reachesProtectedFile is the second, still best-effort, pass (Aikido
// 806869499): a command that names the ~/.celeste directory in any of the
// fragments' spellings, or cds and names .celeste, and after that either
// names a protected file by its bare name (cd ~/.celeste; > hooks.json,
// ~/.celeste/x/../hooks.json) or uses a variable, glob or substitution
// (> ~/.celeste/$f.json), which could spell one. It overmatches on purpose:
// a model has no business building paths into ~/.celeste. Indirection that
// never names the directory still gets past it; the OS sandbox is the
// boundary.
func reachesProtectedFile(s string, fragments []string) (string, bool) {
	dirs := map[string]bool{}
	for _, f := range fragments {
		if i := strings.Index(f, ".celeste/"); i > 0 {
			dirs[f[:i+len(".celeste")]] = true
		}
	}
	if cdCommand.MatchString(s) {
		dirs[".celeste"] = true
	}
	for dir := range dirs {
		start := 0
		for {
			idx := strings.Index(s[start:], dir)
			if idx < 0 {
				break
			}
			end := start + idx + len(dir)
			start = end
			if end < len(s) && isFilenameContinuationByte(s[end]) {
				continue // .celestex, .celeste.bak
			}
			rest := s[end:]
			for _, base := range protectedBases {
				if containsProtectedFragment(rest, base) {
					return dir + "/" + base, true
				}
			}
			if strings.ContainsAny(rest, "$*?[{`") {
				return dir + " (with a variable or glob after it)", true
			}
		}
	}
	return "", false
}

func containsProtectedFragment(s, fragment string) bool {
	start := 0
	for {
		idx := strings.Index(s[start:], fragment)
		if idx < 0 {
			return false
		}
		end := start + idx + len(fragment)
		if end == len(s) || !isFilenameContinuationByte(s[end]) {
			return true
		}
		start = end
	}
}

// isFilenameContinuationByte reports whether b could continue a filename
// immediately after a protected fragment, so "hooks.json.bak" isn't treated
// as a hit but "hooks.json*", "hooks.json$u", "hooks.json{,}" and
// "hooks.json," are: those aren't valid bare filename characters, so a shell
// would treat them as glob/expansion/separator syntax, not extension text.
func isFilenameContinuationByte(b byte) bool {
	switch {
	case b >= 'A' && b <= 'Z', b >= 'a' && b <= 'z', b >= '0' && b <= '9':
		return true
	case b == '.' || b == '_' || b == '-':
		return true
	default:
		return false
	}
}
