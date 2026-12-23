package builtin

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/checkpoints"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/atomicfile"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/pathutil"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/realroot"
)

// resolvePath checks that the resolved absolute path stays within the workspace.
func resolvePath(workspace, input string, forWrite bool) (string, error) {
	path, _, err := resolvePathReal(workspace, input, forWrite)
	return path, err
}

// resolvePathReal is resolvePath that also returns realPath, the
// symlink-resolved path it checked. Readers open realPath through
// readFileNoFollow and the write tools write to it (2.0 W4), so a symlink
// swapped in after the check fails instead of escaping the workspace.
func resolvePathReal(workspace, input string, forWrite bool) (path, realPath string, err error) {
	workspace = filepath.Clean(workspace)
	if input == "" {
		input = "."
	}

	var candidate string
	if filepath.IsAbs(input) {
		candidate = filepath.Clean(input)
	} else {
		candidate = filepath.Clean(filepath.Join(workspace, input))
	}

	if !pathutil.Within(workspace, candidate) {
		return "", "", fmt.Errorf("path escapes workspace: %s", input)
	}

	// The check above is lexical, so a symlink inside the workspace that
	// points outside it would pass. Resolve symlinks on both sides and check
	// again (#187).
	realWorkspace, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		realWorkspace = workspace
	}
	realCandidate, err := resolveExisting(candidate)
	if err != nil {
		return "", "", fmt.Errorf("resolve %s: %w", input, err)
	}
	if !pathutil.Within(realWorkspace, realCandidate) {
		return "", "", fmt.Errorf("path escapes workspace through a symlink: %s", input)
	}
	if forWrite {
		if reason := protectedHookFile(candidate, realCandidate); reason != "" {
			return "", "", fmt.Errorf("%s", reason)
		}
	}
	return candidate, realCandidate, nil
}

// resolveExisting resolves symlinks in the longest existing prefix of path and
// re-attaches the rest, so a file that doesn't exist yet can still be checked.
// A dangling symlink is an error: writing through it would create its target,
// wherever that is.
func resolveExisting(path string) (string, error) {
	rest := ""
	cur := path
	for {
		if _, err := os.Lstat(cur); err == nil {
			real, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", err
			}
			return filepath.Join(real, rest), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return path, nil
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// maxEditBytes caps the file patch_file and splice_file (and the
// .grimoire stamp) read into memory.
const maxEditBytes = 16 << 20

// openRegularFile opens real (resolvePathReal's second result) through
// openNoFollow and refuses anything but a regular file: a FIFO or device
// in the workspace is never read, so it cannot block a tool.
func openRegularFile(real string) (*os.File, error) {
	f, err := openNoFollow(real)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s is not a regular file", filepath.Base(real))
	}
	return f, nil
}

// hardLinkError refuses a file with more than one hard link. Its other
// names may be outside the workspace (a link to ~/.zshrc made by sandboxed
// bash), and reading or rewriting it in place would go through them; the
// tools that read and edit files refuse it instead (Aikido 806869894).
func hardLinkError(real string) error {
	return fmt.Errorf("%s has more than one hard link: celeste won't read or edit a file whose other names may be outside the workspace", filepath.Base(real))
}

// readFilePrefix reads at most n bytes of the regular file at real, and
// reports its size (at least the bytes read).
func readFilePrefix(real string, n int64) (data []byte, size int64, err error) {
	f, err := openRegularFile(real)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil {
		if hardLinked(real, info) {
			return nil, 0, hardLinkError(real)
		}
		size = info.Size()
	}
	data, err = io.ReadAll(io.LimitReader(f, n))
	if err != nil {
		return nil, 0, err
	}
	return data, max(size, int64(len(data))), nil
}

// readFileNoFollow reads the whole regular file at real, refusing one over
// limit bytes before reading it into memory.
func readFileNoFollow(real string, limit int64) ([]byte, error) {
	data, size, err := readFilePrefix(real, limit+1)
	if err != nil {
		return nil, err
	}
	if size > limit {
		return nil, fmt.Errorf("file is too large: %d bytes (max %d)", size, limit)
	}
	return data, nil
}

func getStringArg(args map[string]any, key, fallback string) string {
	if v, ok := args[key]; ok {
		switch s := v.(type) {
		case string:
			return s
		case fmt.Stringer:
			return s.String()
		}
	}
	return fallback
}

func getBoolArg(args map[string]any, key string, fallback bool) bool {
	if v, ok := args[key]; ok {
		switch b := v.(type) {
		case bool:
			return b
		case string:
			parsed, err := strconv.ParseBool(strings.TrimSpace(b))
			if err == nil {
				return parsed
			}
		}
	}
	return fallback
}

func getIntArg(args map[string]any, key string, fallback int) int {
	if v, ok := args[key]; ok {
		switch n := v.(type) {
		case int:
			return n
		case int32:
			return int(n)
		case int64:
			return int(n)
		case float32:
			return int(n)
		case float64:
			return int(n)
		case string:
			parsed, err := strconv.Atoi(strings.TrimSpace(n))
			if err == nil {
				return parsed
			}
		}
	}
	return fallback
}

func fileSize(info os.FileInfo) int64 {
	if info == nil {
		return 0
	}
	return info.Size()
}

// workspaceRoot opens the real workspace as an os.Root and names real
// (resolvePathReal's second result) inside it. The write tools do their
// I/O through it: os.Root refuses, at every component and without a race,
// a symlink or ".." leading out of the workspace, so a directory swapped
// for a symlink after resolvePathReal's check cannot take a write outside
// (Aikido 806869649). The root itself is opened by realroot.Open, so the
// workspace or a directory above it replaced by a symlink after the check
// is refused too (Aikido review of #421).
// testHookBeforeWorkspaceOpen runs between the workspace check and the
// open; tests replace the workspace there.
var testHookBeforeWorkspaceOpen func()

func workspaceRoot(workspace, real string) (*os.Root, string, error) {
	ws := filepath.Clean(workspace)
	if r, err := filepath.EvalSymlinks(ws); err == nil {
		ws = r
	}
	rel, err := filepath.Rel(ws, real)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, "", fmt.Errorf("%s is outside the workspace", real)
	}
	if testHookBeforeWorkspaceOpen != nil {
		testHookBeforeWorkspaceOpen()
	}
	root, err := realroot.Open(ws)
	if err != nil {
		return nil, "", err
	}
	return root, rel, nil
}

// atomicWrite replaces real, a path inside workspace, through a temp file
// in its directory and a rename (2.0 W4 ruling 5): a reader never sees a
// half-written file, an existing file keeps its mode, a new one gets perm
// under the umask. real is the symlink-resolved path resolvePathReal
// checked; a symlink found there now is replaced, not followed, and the
// whole write goes through workspaceRoot. A file with several hard links
// is refused (hardLinkError).
func atomicWrite(workspace, real string, data []byte, perm os.FileMode) error {
	root, rel, err := workspaceRoot(workspace, real)
	if err != nil {
		return err
	}
	defer root.Close()
	fi, lerr := root.Lstat(rel)
	if lerr == nil && hardLinked(real, fi) {
		return hardLinkError(real)
	}
	if errors.Is(lerr, os.ErrNotExist) {
		// Create a new file first, so its mode is perm under the umask as
		// with os.WriteFile; the replace below then keeps that mode. A
		// failed replace removes it again.
		f, err := root.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			_ = root.Remove(rel)
			return err
		}
		if err := atomicfile.ReplaceIn(root, rel, data, perm); err != nil {
			_ = root.Remove(rel)
			return err
		}
		return nil
	}
	return atomicfile.ReplaceIn(root, rel, data, perm)
}

// writeFileFunc writes a whole file for write_file, patch_file and
// splice_file. Tests replace it to make a write fail after its checkpoint
// (2.0 F4); only serial tests may, restoring it with t.Cleanup.
var writeFileFunc = atomicWrite

// notReadMessage is the must-read refusal, naming the path as the model
// wrote it (2.0 W4 ruling 6).
func notReadMessage(path string) string {
	return fmt.Sprintf("read_file %s first: celeste edits an existing file only after reading it in this session", path)
}

// checkRead applies the must-read-before-edit rule for target (the path
// the model gave is shown); "" when the edit may go ahead.
func checkRead(ft *checkpoints.FileTracker, target, shown string) string {
	if ft == nil {
		return ""
	}
	err := ft.CheckRead(target)
	if errors.Is(err, checkpoints.ErrNotRead) {
		return notReadMessage(shown)
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// commit records, after a call's writes succeeded, the state each file
// was left in (checkpoints.Entry.After), closing its checkpoints. A commit
// that fails leaves the entry without it, so undoing it warns.
func commit(ckpts ...*checkpoints.Checkpoint) {
	for _, c := range ckpts {
		if c != nil {
			_ = c.Commit()
		}
	}
}

// rollback undoes the checkpoints a failed call took, newest first, and
// returns msg with any rollback failure appended.
func rollback(msg string, ckpts ...*checkpoints.Checkpoint) string {
	for i := len(ckpts) - 1; i >= 0; i-- {
		if ckpts[i] == nil {
			continue
		}
		if err := ckpts[i].Rollback(); err != nil {
			msg += fmt.Sprintf("; restoring %s failed: %v", ckpts[i].Entry().Path, err)
		}
	}
	return msg
}

// positionalFile returns name in a form an external program (ffprobe,
// afplay, mpg123, ffplay) reads as a file, not an option: a relative name
// that starts with '-' gets a "./" prefix.
func positionalFile(name string) string {
	if strings.HasPrefix(name, "-") {
		return "./" + name
	}
	return name
}

// ReadSnapshotFile applies the file tools' no-follow, regular-file and
// hard-link checks to a canonical workspace path for a managed review.
func ReadSnapshotFile(workspace, rel string, limit int64) ([]byte, error) {
	if !filepath.IsLocal(rel) {
		return nil, errors.New("nonlocal snapshot file")
	}
	return readFileNoFollow(filepath.Join(workspace, rel), limit)
}

// CommitSnapshotPatch checks the same protected files and no-follow write
// boundary as patch_file, with a caller-bound, exact preimage. Never fuzz.
func CommitSnapshotPatch(ws, path, before, after string) error {
	if !filepath.IsLocal(path) || before == after {
		return errors.New("invalid snapshot patch")
	}
	target, real, err := resolvePathReal(ws, path, true)
	if err != nil || target != real {
		return errors.New("patch target changed")
	}
	if _, err = guardProtectedWrite(target); err != nil {
		return err
	}
	data, err := readFileNoFollow(real, maxEditBytes)
	if err != nil || string(data) != before {
		return errors.New("preimage changed")
	}
	return writeFileFunc(ws, real, []byte(after), 0644)
}
