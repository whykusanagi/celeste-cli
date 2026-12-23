package subagents

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
)

// Fugu may fill every optional field even for an ordinary read-only task.
// Keep the type and the parent's workspace while ignoring inert placeholders.
func TestSpawnAgentProviderDefaults(t *testing.T) {
	for _, typ := range []Type{TypeExplore, TypeReview} {
		t.Run(string(typ), func(t *testing.T) {
			srv := fakeprovider.NewOpenAI(t,
				fakeprovider.Turn{ToolCalls: []fakeprovider.ToolCall{{ID: "s1", Name: "submit_result", Args: `{"summary":"graph checked"}`}}},
				fakeprovider.Turn{Text: "TASK_COMPLETE"})
			m, _, ws, _ := fakeManager(t, srv)
			tool := NewSpawnAgentTool(m)
			var input map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
     "goal":"Check the graph", "type":"explore", "workspace":"",
     "max_turns":14, "background_after":0, "isolate_worktree":false,
     "task_id":"graph-image-flow", "depends_on":[], "optional_depends_on":[],
     "managed_run":"", "return_to":"",
     "persona":{"flirt":0,"lewdness":0,"preset":"","r18":false,"register":0,"warmth":0}
   }`), &input))
			input["type"] = string(typ)
			require.NoError(t, tool.ValidateInput(input))
			// The same shape pointing at a sibling still fails before dispatch.
			input["workspace"] = t.TempDir()
			res, err := tool.Execute(t.Context(), input, nil)
			require.NoError(t, err)
			require.True(t, res.Error)
			require.Contains(t, res.Content, "outside the current workspace")
			require.Empty(t, srv.Requests())
			input["workspace"] = ""
			res, err = tool.Execute(t.Context(), input, nil)
			require.NoError(t, err)
			require.False(t, res.Error, res.Content)
			run, ok := m.GetRun("graph-image-flow")
			require.True(t, ok)
			require.Equal(t, typ, run.Type)
			require.Equal(t, ws, run.Workspace)
			require.Nil(t, run.sliders)
			require.Nil(t, run.Handoff)
			require.Equal(t, "graph checked", run.Summary)
			offered := jsonString(srv.Requests()[0].Body["tools"])
			require.NotContains(t, offered, `"write_file"`)
			require.NotContains(t, offered, `"bash"`)
		})
	}
}

func TestSpawnAgentPlaceholderGuardrails(t *testing.T) {
	tool := NewSpawnAgentTool(NewManager(&config.Config{}, t.TempDir(), false))
	for _, persona := range []any{false, "default", map[string]any{"flirt": "0"}, map[string]any{"unknown": false}, map[string]any{"preset": "custom"}, map[string]any{"r18": true}, map[string]any{"warmth": 1.0}} {
		input := map[string]any{"type": "review", "goal": "review", "persona": persona}
		require.ErrorContains(t, tool.ValidateInput(input), "persona off")
	}
	for _, bad := range []map[string]any{
		{"managed_run": "", "return_to": "previous"},
		{"managed_run": "", "optional_depends_on": []any{"optional"}},
		{"managed_run": " "}, {"managed_run": false}, {"return_to": "../other"},
		{"managed_run": "saved", "return_to": "", "task_id": ""},
		{"managed_run": "saved", "return_to": "", "task_id": "child", "depends_on": []any{"child"}},
	} {
		require.Error(t, scopeOptions(bad, &SpawnOptions{Type: TypeExplore}), "%v", bad)
	}
	opts := SpawnOptions{Type: TypeReview}
	require.NoError(t, scopeOptions(map[string]any{"managed_run": "saved", "return_to": "", "task_id": "child"}, &opts))
	require.Equal(t, "saved", opts.ManagedRun)
	require.Empty(t, opts.ReturnTo)
}
