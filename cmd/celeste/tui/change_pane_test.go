package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/gittest"
)

func TestChangeInspector(t *testing.T) {
	m := newAuditApp(t, nil, 80, 24)
	m.input = m.input.SetValue("keep this draft")
	dir := m.workDir
	gittest.Run(t, dir, "init", "-q")
	file := filepath.Join(dir, "main.go")
	require.NoError(t, os.WriteFile(file, []byte("package p\nfunc Foo() {}\n"), 0o600))
	gittest.Run(t, dir, "add", "main.go")
	gittest.Run(t, dir, "commit", "-q", "-m", "initial")
	require.NoError(t, os.WriteFile(file, []byte("package p\nfunc Foo() { println(1) } // \x1b[2J\n"+strings.Repeat("// row\n", 30)), 0o600))
	m, read := step(t, m, tea.KeyMsg{Type: tea.KeyF3})
	require.NotNil(t, read)
	ready := read()
	m, _ = step(t, m, ready)
	require.NotNil(t, m.changes)
	require.Contains(t, auditView(m), "+func Foo()")
	require.Contains(t, auditView(m), `\x1b[2J`)
	assertFrameFits(t, auditView(m), 80, 24)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	require.Positive(t, m.changes.offset)
	m, read = step(t, m, tea.KeyMsg{Type: tea.KeyF4})
	require.NotNil(t, read)
	m, _ = step(t, m, read())
	m, _ = step(t, m, ready)
	require.Contains(t, auditView(m), "No index")
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyF4})
	require.Nil(t, m.changes)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyF3})
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Nil(t, m.changes)
	require.Equal(t, "keep this draft", m.input.Value())
	require.Empty(t, m.chat.GetMessages())
}

func TestChangeInspectorImpactRows(t *testing.T) {
	rows := impactLinks(&codegraph.ImpactResult{
		DirectlyChanged: []codegraph.ImpactSymbol{{Name: "Foo", File: "pkg/main.go", Line: 2}},
		AffectedCallers: []codegraph.ImpactSymbol{{Name: "TestFoo", File: "pkg/main_test.go", Line: 9}},
	}, nil, nil)
	got := strings.Join(rows, "\n")
	for _, want := range []string{"may be stale", "pkg/main.go:2", "3 hops", "[test candidate] TestFoo", "pkg/main_test.go:9"} {
		require.Contains(t, got, want)
	}
}

func TestSnapshotLinksBackToOriginalHunk(t *testing.T) {
	raw := []byte("diff --git a/file b/file\n--- a/file\n+++ b/file\n@@ -2 +2 @@\n-old\n+++ b/fake\n@@ -8 +8 @@\n-a\n+b\n")
	s := parseChangeSnapshot(raw, false, nil)
	require.Len(t, s.ranges, 2)
	require.Equal(t, "file", s.ranges[1].File)
	require.Contains(t, s.rows[0], "+2 −2")
	require.Len(t, s.hunks, 2)
	m := newAuditApp(t, nil, 80, 24)
	m.changes = &changePane{kind: "diff", snapshot: s, lines: s.rows}
	m = m.changeKey("enter")
	require.Equal(t, s.hunks[0], m.changes.cursor)
	m = m.changeKey("]")
	require.Equal(t, s.hunks[1], m.changes.cursor)
	links := map[int]int{}
	target := codegraph.ImpactOrigin{File: "file", Line: 8}
	impact := impactLinks(&codegraph.ImpactResult{DirectlyChanged: []codegraph.ImpactSymbol{{Name: "callee", Origin: &target}}, AffectedCallers: []codegraph.ImpactSymbol{{Name: "caller", Via: []string{"callee"}, Origin: &target}}}, s, links)
	require.Contains(t, strings.Join(impact, "\n"), "depth 1 → callee")
	require.Len(t, links, 3)
	for row := range links {
		m.changes = &changePane{kind: "impact", snapshot: s, lines: impact, links: links, cursor: row}
		m = m.changeKey("enter")
		require.Equal(t, "diff", m.changes.kind)
		require.Equal(t, s.hunks[1], m.changes.cursor)
	}
	require.Empty(t, parseChangeSnapshot(raw, true, nil).ranges)
}
