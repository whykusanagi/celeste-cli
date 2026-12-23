package tui

import (
	"os"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func reducedMotion() bool { return os.Getenv("CELESTE_REDUCED_MOTION") == "1" }

// Apply substitutions to interface labels only. Never transliterate a draft,
// a command, a path, or the bytes under review.
var asciiLabels = strings.NewReplacer(
	"✓", "+", "✗", "x", "⚠", "!", "●", "*", "◇", "o", "◆", "*",
	"▀", "-", "░", ".", "▒", ":", "▓", "#", "█", "#", "─", "-", "│", "|", "╰", "+", "├", "+", "┤", "+", "┴", "+", "┼", "+", "╭", "+", "╮", "+", "╯", "+",
	"↑", "^", "↓", "v", "→", ">", "←", "<", "›", ">", "❯", ">", "▸", ">", "·", "|", "•", "|", "…", ".", "–", "-", "×", "x",
)

func chrome(s string) string {
	if asciiMode() {
		return asciiLabels.Replace(s)
	}
	return s
}

func terminalFrame(s string) string {
	if os.Getenv("NO_COLOR") != "" {
		return ansi.Strip(s)
	}
	return s
}

func asciiMode() bool { return os.Getenv("CELESTE_ASCII") == "1" }
