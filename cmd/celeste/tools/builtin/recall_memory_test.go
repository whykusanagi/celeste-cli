package builtin

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/memories"
)

func TestRecallMemoryScoped(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	ws := t.TempDir()
	tool := NewRecallMemoryTool(ws)
	for i := 0; i < 7; i++ {
		require.NoError(t, tool.store.Save(memories.NewMemory(fmt.Sprintf("note-%d", i), "summary", "project", ws, "needle"+strings.Repeat("a", 5000))))
	}
	require.NoError(t, memories.NewStore(t.TempDir()).Save(memories.NewMemory("other", "needle", "user", "", "sibling")))
	r, err := tool.Execute(context.Background(), map[string]any{"query": "NEEDLE"}, nil)
	require.NoError(t, err)
	require.False(t, r.Error)
	require.Less(t, len(r.Content), 12<<10)
	require.Equal(t, 5, strings.Count(r.Content, "needle"))
	require.NotContains(t, r.Content, "sibling")
	r, _ = tool.Execute(context.Background(), map[string]any{"query": " "}, nil)
	require.True(t, r.Error)
}
