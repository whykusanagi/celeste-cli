package tui

import (
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoreRedactsLogAndSessionResult(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	require.NoError(t, InitLogging())
	defer CloseLogging()
	LogSkillCall("persona_lore", map[string]any{"query": "query-canary"})
	LogSkillResult("persona_lore", "result-canary", nil)
	LogSkillResult("persona_lore", "result-canary", errors.New("error-canary"))
	data, err := os.ReadFile(GetLogPath())
	require.NoError(t, err)
	require.Contains(t, string(data), "persona_lore")
	require.NotContains(t, string(data), "canary")
	session := SessionMessagesFromChat([]ChatMessage{{Role: "tool", Name: "persona_lore", Content: "result-canary"}})
	require.Len(t, session, 1)
	require.NotContains(t, session[0].Content, "canary")
}
