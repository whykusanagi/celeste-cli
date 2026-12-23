package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/stretchr/testify/require"
)

func TestMarkdownResourceList(t *testing.T) {
	links := resources("[Guide](https://example.org/a?q=x) [File](./src/main.go#L42) <https://example.org/a?q=x>\n\n`[ignore](hidden)`\n\n[Outside](../no) [Script](javascript:open) [Credentials](https://example:password@host/a)\n\n```\n[code](hidden)\n```")
	require.Equal(t, []resource{{"Guide", "https://example.org/a?q=x"}, {"File", "src/main.go#L42"}}, links)
	require.True(t, looksLikeMarkdown("[x](a)"))
}

func TestMarkdownResourceCopyMatchesDisplayedList(t *testing.T) {
	m := newAuditApp(t, nil, 80, 24)
	m.chat = m.chat.AddAssistantMessage("[Read **this**](docs/one.md)")
	m, _ = m.showLinks(nil)
	require.Equal(t, []resource{{"Read this", "docs/one.md"}}, m.listedLinks)
	_, cmd := m.showLinks([]string{"copy", "1"})
	require.NotNil(t, cmd) // Do not access the system clipboard in a test.
	m.chat = m.chat.AddAssistantMessage("[Read this](docs/two.md)")
	m, cmd = m.showLinks([]string{"copy", "1"})
	require.Nil(t, cmd)
	require.Contains(t, m.status.text, "/links")
}

func TestOpenReviewedResource(t *testing.T) {
	m := newAuditApp(t, nil, 80, 24)
	require.NoError(t, os.WriteFile(filepath.Join(m.workDir, "note.txt"), []byte("alpha\r\nbravo\x1b[2J\ncharlie"), 0600))
	m.chat = m.chat.AddAssistantMessage("[read](note.txt#L2)")
	_, cmd := m.showLinks([]string{"open", "1"})
	require.Nil(t, cmd)
	m, _ = m.showLinks(nil)
	m, cmd = m.showLinks([]string{"open", "1"})
	require.NotNil(t, cmd)
	result := cmd()
	m, _ = step(t, m, result)
	require.NotNil(t, m.reader)
	require.Equal(t, 1, m.reader.line)
	require.Contains(t, auditView(m), "bravo")
	require.NotContains(t, m.View(), "\x1b[2J")
	assertFrameFits(t, auditView(m), 80, 24)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m, _ = step(t, m, result)
	require.Nil(t, m.reader)
	m.chat = m.chat.AddAssistantMessage("[other](https://example.org)")
	_, cmd = m.showLinks([]string{"open", "1"})
	require.Nil(t, cmd)
	for _, target := range []string{"../bad", "file:///tmp/bad", "https://secret@example.org", "//example.org/a", "javascript:alert(1)", "%2e%2e%2fsecret"} {
		_, cmd = m.openResource(target)
		require.Nil(t, cmd, target)
	}
}
