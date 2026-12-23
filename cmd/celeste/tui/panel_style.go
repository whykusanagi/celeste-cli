package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

var (
	panelAccent   = lipgloss.NewStyle().Foreground(ColorAccentGlow).Bold(true)
	panelLabel    = lipgloss.NewStyle().Foreground(ColorText)
	panelMuted    = lipgloss.NewStyle().Foreground(ColorTextSecondary)
	panelKey      = lipgloss.NewStyle().Foreground(ColorCyanLight)
	panelLine     = lipgloss.NewStyle().Foreground(ColorBorderLight)
	panelSelected = lipgloss.NewStyle().Foreground(ColorText).Background(ColorSelectionFill).Bold(true)
)

func panelRule(width int) string {
	return panelLine.Render(strings.Repeat(chrome("─"), max(0, width)))
}

// The title takes precedence over the brand and optional right-hand detail.
func panelHeading(title, detail string, width int) string {
	title = termsafe.Line(title)
	detail = termsafe.Line(detail)
	left := "  " + panelAccent.Render("Celeste") + panelLine.Render("  /  ") + panelLabel.Render(title)
	if lipgloss.Width(left) > width-2 {
		left = panelAccent.Render(title)
	}
	right := panelMuted.Render(detail) + "  "
	if gap := width - lipgloss.Width(left) - lipgloss.Width(right); gap >= 2 {
		left += strings.Repeat(" ", gap) + right
	}
	return fitWidth(left, width) + "\n" + panelRule(width)
}

// panelKeys styles key names independently. Drop whole hints when space
// runs out, keeping the exit or cancel key available.
func panelKeys(keys string, width int) string {
	var hints []string
	keepLast := false
	for _, item := range strings.Split(keys, "|") {
		name, action, _ := strings.Cut(strings.TrimSpace(item), " ")
		keepLast = name == "Esc" || name == "Ctrl+C×2"
		hint := panelKey.Render(chrome(name))
		if action != "" {
			hint += " " + panelMuted.Render(chrome(action))
		}
		hints = append(hints, hint)
	}
	for len(hints) > 1 {
		row := "  " + strings.Join(hints, "   ")
		if lipgloss.Width(row) <= width {
			return row
		}
		i := len(hints) - 1
		if keepLast {
			i--
		}
		hints = append(hints[:i], hints[i+1:]...)
	}
	return fitWidth("  "+hints[0], width)
}

func panelFocus(text string, width int) string {
	return panelSelected.Render(padRight(chrome(" › ")+termsafe.Line(text), width))
}
