package tui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTerminalPreferences(t *testing.T) {
	t.Setenv("CELESTE_ASCII", "1")
	t.Setenv("CELESTE_REDUCED_MOTION", "1")
	t.Setenv("NO_COLOR", "1")
	m := newAuditApp(t, nil, 120, 32)
	require.Equal(t, "+-->", chrome("╰──→"))
	require.Equal(t, ThinkingAnimation(0), ThinkingAnimation(17))
	require.Equal(t, "*", StreamingSpinner(3))
	m.typingContent = "one full reply"
	require.Equal(t, len(m.typingContent), m.typingStep())
	progress, _ := m.toolProgress.Update(TickMsg{})
	require.Equal(t, 0, progress.spinFrame)
	require.Contains(t, m.View(), "Celeste CLI")
	require.NotContains(t, m.View(), "\x1b")
	m.input.capture = true
	m.pasteFrame = "\x1b[31m示例→✓.txt\x1b[0m"
	require.Equal(t, "示例→✓.txt", m.View())
	m.input.capture = false
	m, _ = step(t, m, PermissionRequestMsg{Digest: strings.Repeat("a", 64), ToolName: "read", Arguments: "示例→✓.txt", Response: make(chan PermissionResponse, 1)})
	require.Contains(t, m.View(), "示例→✓.txt")
	require.Contains(t, m.View(), "> Deny")
	assertFrameFits(t, m.View(), 120, 32)

}
