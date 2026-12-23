package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
)

func TestGraphOverviewFocusAndCounts(t *testing.T) {
	g := NewGraphModel(nil)
	g.width, g.height = 48, 16
	g.nodes = []graphNode{{File: "shapes.py", Count: 1}}
	g.searchQuery = "shapes"
	g.filter()
	g.symbols = []codegraph.Symbol{{Name: "draw", Kind: codegraph.SymbolMethod, Line: 7}}
	frame := stripANSI(g.View())
	assertFrameFits(t, frame, g.width, g.height)
	for _, label := range []string{"1 file", "1 match", "1 symbol", "method", "draw", "Esc back"} {
		require.Contains(t, frame, label)
	}
	require.NotContains(t, frame, "1 matches")
	require.NotContains(t, frame, "1 symbols")
	require.NotContains(t, frame, "1 files")
	t.Setenv("CELESTE_ASCII", "1")
	g.nodes[0].File = "図.go"
	frame = stripANSI(g.View())
	require.Contains(t, frame, "> 図.go")
	require.Contains(t, frame, "> method")
	require.NotContains(t, frame, "›")
}

func TestGraphTreeReservesGutter(t *testing.T) {
	t.Setenv("CELESTE_ASCII", "0")
	dir := t.TempDir()
	for file, body := range map[string]string{
		"go.mod":                              "module example.org/p\n\ngo 1.22\n",
		"main.go":                             "package main\nfunc main(){greet()}\n",
		strings.Repeat("界", 25) + "helper.go": "package main\nfunc greet() {}\n",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte(body), 0600))
	}
	idx, err := codegraph.NewIndexer(dir, filepath.Join(t.TempDir(), "graph.db"))
	require.NoError(t, err)
	defer idx.Close()
	require.NoError(t, idx.Build())
	for _, w := range []int{48, 80} {
		frame := stripANSI(RenderCodeGraphConstellation(idx, w))
		require.LessOrEqual(t, lipgloss.Width(frame), w, frame)
		require.Contains(t, frame, "1 connection")
		require.NotContains(t, frame, "1 connections")
		first := -1
		for _, row := range strings.Split(frame, "\n") {
			before, _, ok := strings.Cut(row, "█")
			if !ok {
				continue
			}
			require.True(t, strings.HasSuffix(before, " "), row)
			if first < 0 {
				first = lipgloss.Width(before)
			} else {
				require.Equal(t, first, lipgloss.Width(before))
			}
		}
		require.Positive(t, first)
		require.Contains(t, frame, "helper.go")
	}
}
