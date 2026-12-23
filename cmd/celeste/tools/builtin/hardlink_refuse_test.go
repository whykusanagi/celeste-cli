package builtin

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

// Aikido 806869894: a workspace name hard-linked to a file outside the
// workspace is refused by every read and edit tool, and the outside file
// is left as it was.
func TestToolsRefuseHardLinkedFile(t *testing.T) {
	ws, outside := t.TempDir(), t.TempDir()
	b := filepath.Join(outside, "b")
	const original = "secret\n"
	put(t, b, original)
	if err := os.Link(b, filepath.Join(ws, "a")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	src := filepath.Join(ws, "src.txt")
	put(t, src, "x\n")
	for _, c := range []struct {
		name  string
		tool  tools.Tool
		input map[string]any
	}{
		{"read_file", NewReadFileTool(ws), map[string]any{"path": "a"}},
		{"write_file", NewWriteFileTool(ws), map[string]any{"path": "a", "content": "planted"}},
		{"write_file append", NewWriteFileTool(ws), map[string]any{"path": "a", "content": "planted", "append": true}},
		{"patch_file", NewPatchFileTool(ws), map[string]any{"path": "a", "old_string": "secret", "new_string": "planted"}},
		{"splice_file dest", NewSpliceFileTool(ws), map[string]any{"op": "copy", "source": "src.txt", "dest": "a", "start_line": 1, "end_line": 1}},
		{"splice_file source", NewSpliceFileTool(ws), map[string]any{"op": "move", "source": "a", "dest": "src.txt", "start_line": 1, "end_line": 1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := run(t, c.tool, context.Background(), c.input)
			require.True(t, res.Error, res.Content)
			assert.Contains(t, res.Content, "hard link")
			assert.Equal(t, original, get(t, b))
			assert.Equal(t, "x\n", get(t, src))
		})
	}
}
