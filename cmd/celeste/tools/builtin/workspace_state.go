package builtin

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/atomicfile"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/realroot"
)

// Celeste's own state under <workspace>/.celeste (tasks.json, plan.json)
// sits in a tree the repo controls, so it is read and written through an
// os.Root on the workspace: a committed symlink at the file or at .celeste
// can't point those writes, some of them auto-allowed, at a file outside it
// (Aikido 806869673).

// maxStateBytes caps a state-file read.
const maxStateBytes = 1 << 20

// openWorkspace opens workspace, the user's own cwd, as a root. It is
// resolved first, as workspaceRoot does, since realroot.Open refuses
// symlinks on the path.
func openWorkspace(workspace string) (*os.Root, error) {
	if r, err := filepath.EvalSymlinks(workspace); err == nil {
		workspace = r
	}
	return realroot.Open(workspace)
}

// readStateFile reads rel inside workspace. A missing file satisfies
// errors.Is(err, fs.ErrNotExist); a symlink, FIFO or device is refused.
func readStateFile(workspace, rel string) ([]byte, error) {
	root, err := openWorkspace(workspace)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	fi, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", rel)
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxStateBytes))
}

// writeStateFile atomically replaces rel inside workspace, creating its
// directory with dirPerm. A symlink at rel is replaced, not followed.
func writeStateFile(workspace, rel string, data []byte, dirPerm, perm os.FileMode) error {
	root, err := openWorkspace(workspace)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(rel), dirPerm); err != nil {
		return err
	}
	return atomicfile.ReplaceIn(root, rel, data, perm)
}
