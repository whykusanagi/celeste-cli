package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/require"
)

func TestStackFrameMatchesLipGloss(t *testing.T) {
	for _, parts := range [][]string{nil, {""}, {"a\n", "\n", "b"}, {"one\nshort"}, {"a\n\n", "温度\n✔️\n", "e\u0301", "🔭"}, {"\x1b[35mready\x1b[0m", "\tfile\n", "\x1b[0m"}, {strings.Repeat("✓\n", 101), "A long line at the end"}} {
		require.Equal(t, lipgloss.JoinVertical(lipgloss.Left, parts...), stackFrame(parts))
	}
}
