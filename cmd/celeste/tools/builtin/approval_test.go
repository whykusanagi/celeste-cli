package builtin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/permissions"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

func TestFileApprovalBoundToAction(t *testing.T) {
	for _, change := range []string{"file", "argument", "unchanged"} {
		t.Run(change, func(t *testing.T) {
			ws := t.TempDir()
			path := filepath.Join(ws, "note.txt")
			r := tools.NewRegistry()
			r.Register(NewWriteFileTool(ws))
			r.SetPermissionChecker(permissions.NewChecker(permissions.PermissionConfig{Mode: permissions.ModeStrict}))
			input := map[string]any{"path": "note.txt", "content": "intended"}
			r.SetPromptFunc(func(req tools.PermissionRequest) tools.PermissionResponse {
				require.Len(t, req.Review.Digest, 64)
				require.Equal(t, ws, req.Review.Workspace)
				require.Contains(t, req.Review.Files, "new file")
				if change == "file" {
					require.NoError(t, os.WriteFile(path, []byte("another writer"), 0600))
				}
				if change == "argument" {
					input["content"] = "different"
				}
				return tools.PermissionResponse{Decision: "allow_once"}
			})
			result, err := r.Execute(t.Context(), "write_file", input)
			require.NoError(t, err)
			require.Equal(t, change != "unchanged", result.Error, result.Content)
			if change == "argument" {
				require.NoFileExists(t, path)
				return
			}
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			if change == "file" {
				require.Equal(t, "another writer", string(data))
			} else {
				require.Equal(t, "intended", string(data))
			}
		})
	}
}
