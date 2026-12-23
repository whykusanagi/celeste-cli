package tui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

type resourceReader struct {
	name  string
	lines []string
	line  int
}

type resourceResult struct {
	owner, page *resourceReader
	err         error
}

// Destinations come exclusively from the last displayed, still-current list.
// Local documents stay inside the TUI and never go through a file association.
func (m AppModel) openResource(target string) (AppModel, tea.Cmd) {
	u, err := url.Parse(target)
	if err != nil || u.User != nil || u.Opaque != "" || strings.ContainsAny(target, "\\\"\r\n\x00") {
		m.status = m.status.SetText("Unsupported destination")
		return m, nil
	}
	browser := u.Scheme == "http" || u.Scheme == "https"
	if browser && u.Hostname() == "" || !browser && (u.Scheme != "" || u.Host != "" || !filepath.IsLocal(u.Path) || strings.ContainsAny(u.Path, ":\\")) {
		m.status = m.status.SetText("Unsupported destination")
		return m, nil
	}
	ws := m.projectDir()
	owner := &resourceReader{name: target}
	m.reader = owner
	return m, func() tea.Msg {
		result := resourceResult{owner: owner}
		if browser {
			result.err = openBrowserURL(u.String())
		} else {
			result.page, result.err = readResource(ws, u)
		}
		return result
	}
}

func readResource(ws string, u *url.URL) (*resourceReader, error) {
	const limit = 1 << 20
	root, err := os.OpenRoot(ws)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := filepath.FromSlash(u.Path)
	before, err := root.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() > limit {
		return nil, errors.New("choose a workspace text file up to 1 MiB")
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, before) {
		return nil, errors.New("file changed while opening")
	}
	buf, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(buf) > limit || bytes.IndexByte(buf, 0) >= 0 || !utf8.Valid(buf) {
		return nil, errors.New("requires UTF-8 text up to 1 MiB")
	}
	lines := strings.Split(strings.ReplaceAll(string(buf), "\r\n", "\n"), "\n")
	line := 0
	if strings.HasPrefix(u.Fragment, "L") {
		first, _, _ := strings.Cut(u.Fragment[1:], "-")
		if n, e := strconv.Atoi(first); e == nil && n > 0 {
			line = min(len(lines)-1, n-1)
		}
	}
	return &resourceReader{name: termsafe.Line(u.Path), lines: lines, line: line}, nil
}
func (m AppModel) resourceKey(k tea.KeyMsg) AppModel {
	p := m.reader
	if k.Paste {
		return m
	}
	switch keyName(k) {
	case "esc", "ctrl+c":
		m.reader = nil
	case "up":
		p.line--
	case "down":
		p.line++
	case "pgup":
		p.line -= max(1, m.height-2)
	case "pgdown":
		p.line += max(1, m.height-2)
	case "home":
		p.line = 0
	case "end":
		p.line = len(p.lines) - 1
	}
	p.line = max(0, min(len(p.lines)-1, p.line))
	return m
}
func (m AppModel) resourceView() string {
	p := m.reader
	if len(p.lines) == 0 {
		return m.panelRows(" Opening…", nil, 0, "Esc return")
	}
	count := max(1, m.height-2)
	start := max(0, min(len(p.lines)-count, p.line-count/2))
	var rows []string
	for i := start; i < min(len(p.lines), start+count); i++ {
		line := fmt.Sprintf(" %5d  %s", i+1, termsafe.Line(strings.ReplaceAll(p.lines[i], "\t", "    ")))
		if i == p.line {
			line = graphHotStyle.Render(line)
		}
		rows = append(rows, line)
	}
	return m.panelRows(" Read only · "+p.name, rows, p.line-start, "↑↓ move|PgUp/Dn page|Esc return")
}
