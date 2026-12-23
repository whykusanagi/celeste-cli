package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// SkillsModel renders lightweight runtime status for skill/tool usage in chat view.
type SkillsModel struct {
	currentInput string
	width        int
	height       int

	endpoint       string
	model          string
	skillsEnabled  bool
	nsfw           bool
	skillsCount    int
	disabledReason string

	executingSkill string
	lastCompleted  string
	lastErrorSkill string
	lastError      string
	confirmMode    bool // show confirm/auto indicator
	expanded       bool // false (default) = collapsed: only active signal renders in chat
}

func NewSkillsModel() SkillsModel {
	return SkillsModel{}
}

func (s SkillsModel) SetCurrentInput(input string) SkillsModel {
	s.currentInput = input
	return s
}

func (s SkillsModel) SetSize(width, height int) SkillsModel {
	s.width = width
	s.height = height
	return s
}

func (s SkillsModel) SetExecuting(name string) SkillsModel {
	s.executingSkill = name
	s.lastError = ""
	s.lastErrorSkill = ""
	return s
}

func (s SkillsModel) SetError(name string, err error) SkillsModel {
	s.executingSkill = ""
	s.lastErrorSkill = name
	s.lastError = ""
	if err != nil {
		s.lastError = strings.TrimSpace(err.Error())
	}
	if s.lastError == "" {
		// An empty message must still show the failure, not an older ✓.
		s.lastError = "failed"
	}
	return s
}

func (s SkillsModel) SetCompleted(name string) SkillsModel {
	s.executingSkill = ""
	s.lastCompleted = name
	s.lastError = ""
	s.lastErrorSkill = ""
	return s
}

// ResetStatus drops the last call's tool row: a new session starts without
// the old one's tool status (#398 C1).
func (s SkillsModel) ResetStatus() SkillsModel {
	s.executingSkill = ""
	s.lastCompleted = ""
	s.lastError = ""
	s.lastErrorSkill = ""
	return s
}

func (s SkillsModel) SetConfig(endpoint, model string, enabled bool, nsfw bool, count int, reason string) SkillsModel {
	s.endpoint = endpoint
	s.model = model
	s.skillsEnabled = enabled
	s.nsfw = nsfw
	s.skillsCount = count
	s.disabledReason = reason
	return s
}

// collapsedView renders only meaningful transient signal — a running/failed/
// completed skill — and nothing when idle, so the chat area reclaims the space.
// Rows with free text are fitted, prefix included, to the terminal width and
// end with … when cut (#398 C2).
func (s SkillsModel) collapsedView() string {
	w := s.width
	if w <= 0 {
		w = 80
	}
	switch {
	case s.executingSkill != "":
		return SkillExecutingStyle.Render(" " + fitRow("tool "+s.executingSkill+"…", w-1))
	case s.lastError != "":
		// ✗ marks a failed call the way ✓ marks a completed one (#398 T3).
		return SkillErrorStyle.Render(" " + skillStatusRow(safeLabel(s.lastErrorSkill), "✗", s.lastError, w-1))
	case s.lastCompleted != "":
		return SkillCompletedStyle.Render(" " + skillStatusRow(s.lastCompleted, "✓", "", w-1))
	case !s.skillsEnabled && s.disabledReason != "":
		return SkillErrorStyle.Render(" " + fitRow("Tools off: "+s.disabledReason, w-1))
	default:
		return ""
	}
}

// skillStatusRow is "tool name glyph detail" fitted to w cells. The glyph says
// whether the call worked, so a name that fills the row is cut to leave room
// for it; the detail gets what is left.
func skillStatusRow(name, glyph, detail string, w int) string {
	head := fitRow("tool "+name, w-1-lipgloss.Width(glyph))
	row := head + " " + glyph
	room := w - lipgloss.Width(row) - 1
	if detail == "" || room <= 0 {
		return row
	}
	return row + " " + fitRow(detail, room)
}

func (s SkillsModel) View() string {
	if !s.expanded {
		return s.collapsedView()
	}
	modeLabel := "auto"
	if s.confirmMode {
		modeLabel = "confirm"
	}
	lines := []string{
		skillsHeaderLine(s.skillsEnabled, s.skillsCount),
		fmt.Sprintf("Backend: %s | Model: %s | Mode: %s", safeLabel(s.endpoint), safeLabel(s.model), modeLabel),
	}

	if s.executingSkill != "" {
		lines = append(lines, SkillExecutingStyle.Render("Executing: "+s.executingSkill))
	} else if s.lastError != "" {
		lines = append(lines, SkillErrorStyle.Render("Last error ("+safeLabel(s.lastErrorSkill)+"): "+fitRow(s.lastError, 80)))
	} else if s.lastCompleted != "" {
		lines = append(lines, SkillCompletedStyle.Render("Last completed: "+s.lastCompleted))
	}

	if !s.skillsEnabled && s.disabledReason != "" {
		lines = append(lines, "Reason: "+fitRow(s.disabledReason, 90))
	}

	if hint := skillsInputHint(s.currentInput, s.nsfw, s.skillsEnabled); hint != "" {
		lines = append(lines, hint)
	}

	// Navigation keybinds
	navHint := lipgloss.NewStyle().Foreground(lipgloss.Color("#6b7280")).Render(
		"⇧↑/⇧↓ scroll  PgUp/PgDn page  Home/End jump  Ctrl+K calls  Ctrl+C×2 quit")
	lines = append(lines, navHint)

	content := strings.Join(lines, "\n")
	style := SkillsPanelStyle
	if s.width > 0 {
		panelWidth := s.width - 2
		if panelWidth < 20 {
			panelWidth = 20
		}
		style = style.Width(panelWidth)
	}

	return style.Render(content)
}

func skillsHeaderLine(enabled bool, count int) string {
	if enabled {
		return SkillNameStyle.Render(fmt.Sprintf("Skills: enabled (%d loaded)", count))
	}
	return SkillErrorStyle.Render("Skills: disabled")
}

func skillsInputHint(input string, nsfw, enabled bool) string {
	if nsfw {
		return "Hint: NSFW mode routes through Venice and disables tool calls."
	}
	if !enabled {
		return "Hint: switch to a tool-capable model/provider to enable skills."
	}

	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "Hint: type `skills` to browse available tool functions."
	}
	if strings.HasPrefix(trimmed, "/") {
		return "Hint: slash command detected; commands run before model/tool dispatch."
	}
	return ""
}

func safeLabel(value string) string {
	if strings.TrimSpace(value) == "" {
		return "n/a"
	}
	return value
}
