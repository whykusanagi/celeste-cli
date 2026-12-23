//go:build unix

package builtin

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
)

func TestBashToolPipelineStatus(t *testing.T) {
	for _, dialect := range []string{"bash", "zsh"} {
		t.Run(dialect, func(t *testing.T) {
			tool := NewBashTool(t.TempDir(), nil)
			tool.shell = shellrun.Discover(tool.workspace, "", dialect)
			if !tool.shell.Ready() {
				t.Skip("interpreter unavailable")
			}
			for _, tc := range []struct {
				command string
				code    int
				output  string
			}{
				{"cd . && celeste_missing_rg -n image . | head -n 5", 127, "celeste_missing_rg"},
				{"printf hello | (exit 23) | cat", 23, ""},
				{"printf hello | (exit 11) | (exit 12)", 12, ""},
				{"printf hello | cat", 0, "hello"},
				{"yes | head -n 1", 0, "y"},
				{"(exit 12) | yes | head -n 1", 12, "y"},
				{"true | (exit 141)", 141, ""},
				{"true | cat; exit 141", 141, ""},
				{"false | true || echo recovered", 0, "recovered"},
				{"printf 'literal | text'", 0, "literal | text"},
				{"false | true; exit 0", 0, ""},
			} {
				result, err := tool.Execute(t.Context(), map[string]any{"command": tc.command}, nil)
				require.NoError(t, err)
				var got map[string]any
				require.NoError(t, json.Unmarshal([]byte(result.Content), &got), tc.command)
				require.Equal(t, float64(tc.code), got["exit_code"], result.Content)
				require.Equal(t, tc.command, got["command"])
				require.Contains(t, got["output"], tc.output)
				if tc.code != 0 {
					require.Contains(t, got, "error")
				} else {
					require.NotContains(t, got, "error")
				}
			}
		})
	}
}
