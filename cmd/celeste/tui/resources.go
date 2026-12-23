package tui

import (
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

type resource struct{ label, target string }
type copyResult struct{ err error }

// Extract actual Markdown links, excluding examples in inline or fenced
// code. No network or filesystem operation occurs while reading a reply.
func resources(body string) []resource {
	src := []byte(body)
	doc := goldmark.DefaultParser().Parse(text.NewReader(src))
	var result []resource
	seen := make(map[string]bool)
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		label, target := "", ""
		switch a := n.(type) {
		case *ast.Link:
			var b strings.Builder
			_ = ast.Walk(a, func(child ast.Node, enter bool) (ast.WalkStatus, error) {
				if enter {
					switch part := child.(type) {
					case *ast.Text:
						b.Write(part.Value(src))
						if part.SoftLineBreak() || part.HardLineBreak() {
							b.WriteByte(' ')
						}
					case *ast.String:
						b.Write(part.Value)
					}
				}
				return ast.WalkContinue, nil
			})
			label, target = b.String(), string(a.Destination)
		case *ast.AutoLink:
			label, target = string(a.Label(src)), string(a.URL(src))
		default:
			return ast.WalkContinue, nil
		}
		u, err := url.Parse(target)
		if err != nil || target == "" || len(target) > 4096 || strings.Contains(target, "\\") || strings.IndexFunc(target, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) >= 0 {
			return ast.WalkContinue, nil
		}
		if u.Scheme != "" {
			if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
				return ast.WalkContinue, nil
			}
		} else {
			if u.Host != "" || !filepath.IsLocal(u.Path) || strings.ContainsAny(u.Path, ":\\") || strings.IndexFunc(u.Path, unicode.IsControl) >= 0 {
				return ast.WalkContinue, nil
			}
			u.Path = filepath.ToSlash(filepath.Clean(u.Path))
			u.RawPath = ""
		}
		target = u.String()
		if !seen[target] {
			result = append(result, resource{termsafe.Line(label), target})
			seen[target] = true
		}
		if len(result) >= 32 {
			return ast.WalkStop, nil
		}
		return ast.WalkSkipChildren, nil
	})
	return result
}

func (m AppModel) showLinks(args []string) (AppModel, tea.Cmd) {
	var links []resource
	for i := len(m.chat.messages) - 1; i >= 0; i-- {
		msg := m.chat.messages[i]
		if hidden, _ := msg.Metadata["hidden"].(bool); msg.Role == "assistant" && !hidden && msg.Content != "" {
			links = resources(msg.Content)
			break
		}
	}
	if len(links) == 0 {
		m.listedLinks = nil
		m.status = m.status.SetText("No supported links in the last reply")
		return m, nil
	}
	if len(args) > 0 {
		if len(args) == 2 && (args[0] == "copy" || args[0] == "open") {
			// A reply may arrive between listing a destination and copying it.
			if !slices.Equal(links, m.listedLinks) {
				m.status = m.status.SetText("Run /links to review the current destinations")
				return m, nil
			}
			i, err := strconv.Atoi(args[1])
			if err == nil && i > 0 && i <= len(links) {
				target := links[i-1].target
				if args[0] == "open" {
					return m.openResource(target)
				}
				return m, func() tea.Msg { return copyResult{clipboard.WriteAll(target)} }
			}
		}
		m.status = m.status.SetText("Use /links, /links copy N or /links open N")
		return m, nil
	}
	m.listedLinks = links
	var lines []string
	for i, l := range links {
		lines = append(lines, graphHotStyle.Render(fmt.Sprintf(" %d  %s", i+1, l.label)), graphFilterStyle.Render("    "+termsafe.Line(l.target)))
	}
	lines = append(lines, graphNodeStyle.Render(" /links copy N · /links open N"))
	m.chat = m.chat.AddPlainSystemMessage(strings.Join(lines, "\n"))
	return m, nil
}
