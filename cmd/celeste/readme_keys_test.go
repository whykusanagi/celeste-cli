package main

import (
	"strings"
	"testing"
)

// readmeSection returns the README text under heading up to the next heading
// of the same or a higher level.
func readmeSection(t *testing.T, readme, heading string) string {
	t.Helper()
	_, rest, ok := strings.Cut(readme, "\n"+heading+"\n")
	if !ok {
		t.Fatalf("document has no %q heading", heading)
	}
	level := strings.IndexByte(heading, ' ')
	lines := strings.Split(rest, "\n")
	for i, line := range lines {
		if n := len(line) - len(strings.TrimLeft(line, "#")); n > 0 && n <= level && strings.HasPrefix(line[n:], " ") {
			return strings.Join(lines[:i], "\n")
		}
	}
	return rest
}

// The keyboard table matches the TUI: Ctrl+C cancels and a double tap exits,
// Esc on an empty input interrupts a running turn (#172), and exit is typed
// without a slash (#314).
func TestReadmeKeyboardShortcuts(t *testing.T) {
	readme := repoDoc(t, "README.md")
	keys := readmeSection(t, readme, "### Keyboard shortcuts")
	requireAll(t, "README Keyboard Shortcuts", keys,
		"| `Ctrl+C` | Cancel the running operation. Press again within 3 seconds to exit |",
		"interrupts the running turn",
	)
	requireNone(t, "README Keyboard Shortcuts", keys, "Exit immediately", "Exit gracefully")
	requireNone(t, "README.md", readme, "| `/exit`, `/quit`, `/q` |")
}

// Anthropic usage is counted, cache tokens included (#193, #314).
func TestReferenceAnthropicTokenTracking(t *testing.T) {
	doc := repoDoc(t, "docs/CLI.md")
	tracking := readmeSection(t, doc, "### Token tracking")
	requireAll(t, "CLI token tracking", tracking,
		"Anthropic Claude reports input, output, cache reads and cache writes.",
		"ElevenLabs voice has no chat token report.")
	for _, name := range []string{"README.md", "docs/CLI.md"} {
		requireNone(t, name, repoDoc(t, name), "automatic tracking isn't wired up", "(Anthropic native API, ElevenLabs)")
	}
}

// Keep one comparison and point to it from the product guide.
func TestReadmeComparisonFollowsComparisonDoc(t *testing.T) {
	readme := repoDoc(t, "README.md")
	requireAll(t, "README", readme, "(docs/COMPARISON.md)")
	cmp := repoDoc(t, "docs/COMPARISON.md")
	requireAll(t, "comparison", cmp, "Claude Code", "Codex CLI", "opencode", "Crush",
		"Gemini CLI", "oh-my-pi", "pi",
		"A code graph with structural review", "MCP-server mode", "A character")
	requireNone(t, "README", readme, "OpenClaw", "Picobot", "gptme", "54MB")
}

func TestReadmePointsToReferences(t *testing.T) {
	readme := repoDoc(t, "README.md")
	for _, name := range []string{"docs/CLI.md", "docs/TOOLS.md", "docs/MCP.md"} {
		requireAll(t, "README", readme, "("+name+")")
		requireAll(t, "documentation index", repoDoc(t, "docs/README.md"), "("+strings.TrimPrefix(name, "docs/")+")")
	}
}
