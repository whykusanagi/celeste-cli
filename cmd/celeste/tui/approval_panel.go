package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

type toolApprovalPanel struct {
	req                 PermissionRequestMsg
	lines               []string
	offset, page, focus int
	blocked, seen       bool
}

func (p *toolApprovalPanel) layout(w, h int) {
	p.offset, p.focus, p.page = 0, 0, max(1, h-6)
	p.seen = false
	p.blocked = w < 44 || h < 12 || len(p.req.Arguments) > 256<<10
	if p.blocked {
		return
	}
	req := p.req
	actor := req.Owner.Kind
	if actor == "" {
		actor = "interactive"
	} else if req.Owner.Run != 0 {
		actor += fmt.Sprintf(" #%d", req.Owner.Run)
	}
	var lines []string
	add := func(label, value string) {
		s := label + "  " + termsafe.Text(value)
		lines = append(lines, strings.Split(ansi.Hardwrap(s, w-4, true), "\n")...)
	}
	add("Actor", actor)
	add("Workspace", termsafe.Line(req.Workspace))
	add("Action", req.InputSummary)
	if req.Files != "" {
		add("Current files", req.Files)
		add("Recovery", "Review the diff before undo. File content is checked again before dispatch.")
	} else {
		add("Recovery", "External effects may require manual recovery.")
	}
	add("Checks", "No independent verdict for this call.")
	add("Request SHA-256", req.Digest)
	add("Exact arguments", req.Arguments)
	p.lines = lines
	p.seen = len(lines) <= p.page
}

func (m PermissionPromptModel) reviewKey(k tea.KeyMsg) PermissionPromptModel {
	p := m.review
	if k.Paste || k.Type == tea.KeyRunes && len(k.Runes) > 1 {
		m.typed = true
		m.pick = PermissionResponse{}
		p.focus = 0
		return m
	}
	key := k.String()
	if key == "esc" || key == "ctrl+c" {
		return m.Dismiss()
	}
	if p.blocked {
		return m
	}
	if m.typed {
		if key == "enter" {
			m.typed = false
		}
		return m
	}
	pick := func(f int) {
		p.focus = f
		m.pick = PermissionResponse{}
		if !p.seen {
			return
		}
		switch f {
		case 1:
			m.pick.Decision = "allow_once"
		case 3:
			if !p.req.Forced {
				m.pick = PermissionResponse{Decision: "always_deny", Pattern: m.toolName}
			}
		case 2:
			if !p.req.Forced {
				m.pick = PermissionResponse{Decision: "always_allow", Pattern: m.toolName}
			}
		}
		m.pickAt = keyClock()
	}
	switch key {
	case "tab", "shift+tab":
		count := 4
		if p.req.Forced {
			count = 2
		}
		delta := 1
		if key == "shift+tab" {
			delta = -1
		}
		pick((p.focus + delta + count) % count)
	case "up", "down", "pgup", "pgdown", "home", "end":
		pick(0)
		switch key {
		case "up":
			p.offset--
		case "down":
			p.offset++
		case "pgup":
			p.offset -= p.page
		case "pgdown":
			p.offset += p.page
		case "home":
			p.offset = 0
		case "end":
			p.offset = len(p.lines)
		}
		p.offset = max(0, min(p.offset, len(p.lines)-p.page))
		p.seen = p.seen || p.offset+p.page >= len(p.lines)
	case "enter":
		if p.focus == 0 {
			return m.Dismiss()
		}
		if !p.seen || m.pick.Decision == "" || inBurst(m.pickAt) {
			pick(0)
			return m
		}
		if m.response != nil {
			m.response <- m.pick
		}
		return NewPermissionPromptModel()
	default:
		if p.focus != 0 {
			m.typed = true
			pick(0)
			return m
		}
		switch key {
		case "a":
			pick(1)
		case "A":
			if !p.req.Forced {
				pick(2)
			}
		case "d":
			return m.Dismiss()
		case "D":
			if !p.req.Forced {
				pick(3)
			}
		default:
			if k.Type == tea.KeyRunes || k.Type == tea.KeySpace {
				m.typed = true
			}
		}
	}
	return m
}

func (m PermissionPromptModel) reviewView() string {
	p, w := m.review, m.width
	if p.blocked {
		line := "Esc deny · resize to 44×12"
		if len(p.req.Arguments) > 256<<10 {
			line = "Esc deny · oversized request"
		}
		return fitWidth(graphHotStyle.Render(line), w)
	}
	end := min(len(p.lines), p.offset+p.page)
	rows := []string{graphHeaderStyle.Render(padRight(" Permission Required · "+termsafe.Line(m.toolName), w)),
		graphHotStyle.Render(fitWidth(fmt.Sprintf(" %s · %d–%d of %d", termsafe.Line(m.riskLevel), p.offset+1, end, len(p.lines)), w))}
	for _, s := range p.lines[p.offset:end] {
		rows = append(rows, graphValueStyle.Render("  "+fitWidth(s, w-4)))
	}
	for len(rows) < m.height-4 {
		rows = append(rows, "")
	}
	options := []string{"Deny", "Allow once"}
	if !p.req.Forced {
		options = append(options, "Always allow", "Always deny")
		if w < 51 {
			options = []string{"Deny", "Once", "Allow all", "Deny all"}
		}
	}
	for i, opt := range options {
		if p.focus == i {
			options[i] = graphCursorStyle.Render(chrome("› ") + opt)
		} else {
			options[i] = graphNodeStyle.Render("  " + opt)
		}
	}
	hint := "Tab select · Enter confirm · Esc deny"
	scope := "Only this call"
	if p.req.Forced {
		scope = "Explicit approval · this call only"
	} else if p.focus == 2 || p.focus == 3 {
		scope = "All future calls to " + termsafe.Line(m.toolName)
	} else if p.focus == 0 {
		scope = "Deny this call"
	}
	if !p.seen {
		scope = "PgDn · inspect remaining details first"
	}
	if m.typed {
		scope = "Typing ignored · Enter resets · Esc denies"
	}
	rows = append(rows, graphBarStyle.Render(strings.Repeat(chrome("─"), w)), strings.Join(options, " "), graphHotStyle.Render(scope), graphKeyStyle.Render(chrome(hint)))
	return fitWidth(strings.Join(rows, "\n"), w)
}
