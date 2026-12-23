package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func pickerSize(w, h int) (int, int) {
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	return w, h
}

func pickerCanConfirm(w, h int) bool {
	w, h = pickerSize(w, h)
	return w >= 32 && h >= 7
}

// Keep the decision, separator and keys anchored below the visible entries,
// including after a resize while confirmation is pending.
func pickerView(title, detail string, body []string, notice, keys string, w, h int) string {
	lines := strings.Split(panelHeading(title, detail, w), "\n")
	room := max(0, h-len(lines)-3)
	lines = append(lines, body[:min(len(body), room)]...)
	for len(lines) < h-3 {
		lines = append(lines, "")
	}
	lines = append(lines, lipgloss.NewStyle().Foreground(ColorWarning).Render("  "+notice), panelRule(w), panelKeys(keys, w))
	return fitWidth(strings.Join(lines[len(lines)-h:], "\n"), w)
}
