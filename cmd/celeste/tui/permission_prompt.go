// Package tui provides the Bubble Tea-based terminal UI for Celeste CLI.
// This file contains the permission prompt dialog for tool execution approval.
package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

// PermissionPromptModel renders an inline permission dialog.
type PermissionPromptModel struct {
	review       *toolApprovalPanel
	height       int
	active       bool
	toolName     string
	inputSummary string
	riskLevel    string
	response     chan PermissionResponse
	width        int
	// typed is set by a printable key that is not one of the prompt's
	// (typing meant for the input, a paste). While it is set every
	// printable key is text, so the a in "/plan off" allows nothing, and
	// a hint says how to answer; Enter clears it.
	typed bool
	// pick is the allow answer a or A chose, sent only on Enter: prose
	// that starts with a (or "Always") turns into typing at its second
	// letter instead of allowing. Deny keys answer at once. Decision ""
	// means nothing is picked.
	pick PermissionResponse
	// pickAt is when a or A picked; an Enter in the same burst is part of
	// a paste ("a" and a newline), not a confirmation (#326).
	pickAt time.Time
}

// permissionTypedHint is shown while typed keys are being ignored. d and D
// are text here too (prose like "hello Dan" must not save a deny rule), so
// the prompt's keys work again only after Enter; Esc denies at once.
const permissionTypedHint = "Typing is ignored here. Press Enter, then a or A and Enter to allow, or d or D to deny (Esc denies now)"

// NewPermissionPromptModel creates a new permission prompt model.
func NewPermissionPromptModel() PermissionPromptModel {
	return PermissionPromptModel{}
}

// Init initializes the model (no-op).
func (m PermissionPromptModel) Init() tea.Cmd {
	return nil
}

// SetSize updates the component width.
func (m *PermissionPromptModel) SetSize(width, height int) {
	m.width, m.height = width, height
	if m.simpleTooSmall() {
		m.pick = PermissionResponse{}
	}
	if m.review != nil {
		m.review.layout(width, height)
		m.pick = PermissionResponse{}
	}
}

// Active returns whether the permission prompt is currently displayed.
func (m PermissionPromptModel) Active() bool {
	return m.active
}

// Update handles messages for the permission prompt.
func (m PermissionPromptModel) Update(msg tea.Msg) (PermissionPromptModel, tea.Cmd) {
	switch msg := msg.(type) {
	case PermissionRequestMsg:
		m.active = true
		m.review = nil
		if msg.Digest != "" {
			m.review = &toolApprovalPanel{req: msg}
			m.review.layout(m.width, m.height)
		}
		m.toolName = msg.ToolName
		m.inputSummary = msg.InputSummary
		m.riskLevel = msg.RiskLevel
		m.response = msg.Response
		m.typed = false
		m.pick = PermissionResponse{}

	case tea.KeyMsg:
		if !m.active {
			break
		}
		if m.review != nil {
			return m.reviewKey(msg), nil
		}
		// A hidden decision must never arm a permission change. Esc still denies.
		if key := msg.String(); key == "a" || key == "A" || key == "D" || key == "enter" {
			if _, fits := m.simpleView(); !fits {
				m.pick = PermissionResponse{}
				return m, nil
			}
		}
		if m.simpleTooSmall() {
			if msg.Type == tea.KeyEsc || msg.Type == tea.KeyCtrlC {
				return m.Dismiss(), nil
			}
			m.pick = PermissionResponse{}
			return m, nil
		}
		printable := msg.Paste || msg.Type == tea.KeySpace || msg.Type == tea.KeyRunes
		if printable && (msg.Paste || msg.Type == tea.KeySpace || m.typed || m.pick.Decision != "") {
			// Typing: a paste, a space, any key once typing started, or a
			// second key after a or A.
			m.typed = true
			m.pick = PermissionResponse{}
			return m, nil
		}
		var resp PermissionResponse
		switch msg.String() {
		case "a":
			m.pick = PermissionResponse{Decision: "allow_once"}
			m.pickAt = keyClock()
			return m, nil
		case "A":
			m.pick = PermissionResponse{
				Decision: "always_allow",
				Pattern:  m.buildPattern(),
			}
			m.pickAt = keyClock()
			return m, nil
		case "d", "esc", "ctrl+c":
			// Esc and Ctrl+C dismiss the modal as a denial, so a waiting
			// run (an /orch lane, /agent) is never stuck on it.
			resp = PermissionResponse{Decision: "deny"}
		case "D":
			resp = PermissionResponse{
				Decision: "always_deny",
				Pattern:  m.buildPattern(),
			}
		case "enter":
			// Enter confirms a picked allow; there is no default answer,
			// so otherwise it only clears the hint.
			if m.pick.Decision == "" {
				m.typed = false
				return m, nil
			}
			if inBurst(m.pickAt) {
				// "a" and a newline pasted together: typing.
				m.typed = true
				m.pick = PermissionResponse{}
				return m, nil
			}
			resp = m.pick
		default:
			// Any other printable key is typing; other keys do nothing.
			if printable {
				m.typed = true
			}
			return m, nil
		}
		// Send response and deactivate
		if m.response != nil {
			m.response <- resp
		}
		m.active = false
		m.response = nil
		m.pick = PermissionResponse{}
	}
	return m, nil
}

// Dismiss answers deny and closes the modal: its run has ended. The send
// never blocks (the bridge's channel is buffered; nobody may read it now).
func (m PermissionPromptModel) Dismiss() PermissionPromptModel {
	if m.response != nil {
		select {
		case m.response <- PermissionResponse{Decision: "deny"}:
		default:
		}
	}
	m.active = false
	m.review = nil
	m.response = nil
	return m
}

// buildPattern constructs a rule pattern from the current tool info.
// It returns the bare tool name so that the persisted always-allow/deny rule
// matches ANY future invocation of the same tool, regardless of arguments.
// MatchRule treats a bare name as an exact tool-name match with no argument
// glob, which is the correct "always allow/deny this tool" semantic.
// The truncated inputSummary is used for display only (modal text), not here.
func (m PermissionPromptModel) buildPattern() string {
	return m.toolName
}

// maxPromptSummaryRows caps the rows the call's summary takes in the
// prompt; the rest are counted in a marker row.
const maxPromptSummaryRows = 16

func (m PermissionPromptModel) simpleTooSmall() bool {
	return (m.width > 0 && m.width < 44) || (m.height > 0 && m.height < 12)
}

// View keeps the tool and decision keys visible even when the summary
// is larger than the available terminal.
func (m PermissionPromptModel) View() string {
	if !m.active {
		return ""
	}

	if m.review != nil {
		return m.reviewView()
	}
	view, _ := m.simpleView()
	return view
}

func (m PermissionPromptModel) simpleView() (string, bool) {
	if m.simpleTooSmall() {
		return fitWidth("Esc deny · resize to 44×12", m.width), false
	}
	w := max(m.width, 44)
	inner := w - 2     // between the side borders
	textW := inner - 4 // two columns of padding on each side

	borderStyle := lipgloss.NewStyle().Foreground(ColorBorderGlow)
	titleStyle := lipgloss.NewStyle().Foreground(ColorAccentGlow).Bold(true)
	textStyle := lipgloss.NewStyle().Foreground(ColorText)
	keyStyle := lipgloss.NewStyle().Foreground(ColorCyan).Bold(true)
	mutedStyle := lipgloss.NewStyle().Foreground(ColorTextSecondary)

	// Risk level color
	var riskStyle lipgloss.Style
	switch m.riskLevel {
	case "destructive":
		riskStyle = lipgloss.NewStyle().Foreground(ColorError).Bold(true)
	case "write":
		riskStyle = lipgloss.NewStyle().Foreground(ColorWarning)
	default:
		riskStyle = lipgloss.NewStyle().Foreground(ColorSuccess)
	}

	side := borderStyle.Render("│")
	var lines []string
	// row adds s, wrapped to the box, one bordered row per line.
	row := func(s string) {
		for _, l := range strings.Split(lipgloss.NewStyle().Width(textW).Render(s), "\n") {
			fill := max(textW-lipgloss.Width(l), 0)
			lines = append(lines, side+"  "+l+strings.Repeat(" ", fill)+"  "+side)
		}
	}

	title := " Permission Required "
	topFill := max(inner-1-lipgloss.Width(title), 0)
	lines = append(lines, borderStyle.Render("╭─")+titleStyle.Render(title)+borderStyle.Render(strings.Repeat("─", topFill)+"╮"))

	// The call's name and summary come from the model: every control in
	// them is shown escaped (line breaks kept in the summary), and the
	// summary's rows are capped, so the modal can't hide part of the
	// command or grow past the terminal (which shows only its bottom).
	summary := strings.Split(lipgloss.NewStyle().Width(textW).Render(
		fmt.Sprintf("%s wants to run: %s", termsafe.Line(m.toolName), termsafe.Text(m.inputSummary))), "\n")
	// Measure the controls first. Wrapping varies with the terminal and tool.
	if m.riskLevel != "" {
		row(textStyle.Render("Risk: ") + riskStyle.Render(termsafe.Line(m.riskLevel)))
	}
	lines = append(lines, side+strings.Repeat(" ", inner)+side)

	pattern := m.buildPattern()
	row(keyStyle.Render("[a]") + mutedStyle.Render(" Allow once (then Enter)"))
	row(keyStyle.Render("[A]") + mutedStyle.Render(fmt.Sprintf(" Always allow %q (then Enter)", pattern)))
	row(keyStyle.Render("[d]") + mutedStyle.Render(" Deny (also Esc)"))
	row(keyStyle.Render("[D]") + mutedStyle.Render(fmt.Sprintf(" Always deny %q", pattern)))
	hint := lipgloss.NewStyle().Foreground(ColorWarning).Bold(true)
	switch {
	case m.pick.Decision == "allow_once":
		row(hint.Render("Press Enter to allow once (any other key cancels, Esc denies)"))
	case m.pick.Decision == "always_allow":
		row(hint.Render(fmt.Sprintf("Press Enter to always allow %q (any other key cancels, Esc denies)", pattern)))
	case m.typed:
		row(hint.Render(permissionTypedHint))
	}

	lines = append(lines, borderStyle.Render("╰"+strings.Repeat("─", inner)+"╯"))
	limit := maxPromptSummaryRows
	if m.height > 0 {
		limit = min(limit, m.height-len(lines))
	}
	if len(summary) > limit {
		if limit < 2 {
			return fitWidth("Esc deny · enlarge terminal for details", w), false
		}
		summary = append(summary[:limit-1], fmt.Sprintf("... %d rows not shown. Deny if unsure.", len(summary)-limit+1))
	}
	controls := lines[1:]
	lines = lines[:1:1]
	for _, l := range summary {
		row(textStyle.Render(l))
	}
	return strings.Join(append(lines, controls...), "\n"), true
}
