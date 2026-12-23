// Package tui provides the Bubble Tea-based terminal UI for Celeste CLI.
// This file contains Lip Gloss styles using the corrupted-theme color palette.
package tui

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui/theme"
)

// Corrupted Theme Colors - Celeste Brand Identity
// Aligned with whykusanagi.xyz corrupted voidpunk aesthetic
var (
	// Primary accent colors - magenta/pink corruption
	ColorAccent     = lipgloss.Color(theme.Hex("magenta2")) // Pink (signature)
	ColorAccentGlow = lipgloss.Color("#ff4da6")             // Bright pink glow

	// Purple gradient - abyss/void aesthetic
	ColorPurple     = lipgloss.Color(theme.Hex("purple")) // Primary purple
	ColorPurpleNeon = lipgloss.Color("#c084fc")           // Neon purple
	ColorPurpleDeep = lipgloss.Color("#6b21a8")           // Deep void purple

	// Cyan/blue accents - digital/glitch
	ColorCyan      = lipgloss.Color("#00d4ff") // Bright cyan
	ColorCyanLight = lipgloss.Color("#67e8f9") // Light cyan

	// Background colors - deep void
	ColorBgTertiary = lipgloss.Color(theme.Surface("surfaceElevated")) // Tertiary bg
	ColorBgGlass    = lipgloss.Color(theme.Surface("surfaceElevated")) // Glassmorphic layer

	// Text colors - high contrast
	ColorText          = lipgloss.Color(theme.Text)                // Primary text (bright)
	ColorTextSecondary = lipgloss.Color(theme.TextSecondary)       // Secondary text
	ColorTextMuted     = lipgloss.Color(theme.TextMuted)           // Muted text
	ColorTextGlow      = lipgloss.Color(theme.Semantic("decoded")) // Glowing text

	// Border colors - glassmorphic gradients
	ColorBorder       = lipgloss.Color(theme.Border)          // Primary border
	ColorBorderLight  = lipgloss.Color(theme.BorderLight)     // Light border
	ColorBorderGlow   = lipgloss.Color(theme.Hex("magenta2")) // Glowing border
	ColorBorderPurple = lipgloss.Color(theme.Hex("purple"))   // Purple border

	// Status colors
	ColorSuccess = lipgloss.Color("#22c55e") // Green
	ColorError   = lipgloss.Color("#ef4444") // Red
	ColorWarning = lipgloss.Color("#eab308") // Yellow

	// Corruption/glitch colors
	ColorCorrupt1 = lipgloss.Color("#ff4757") // Red corruption
)

// Data views mirror whykusanagi/corrupted-theme v0.4.0, src/css/variables.css
// and src/lib/corrupted-graph.js. Leave the chat and reveal palette intact.
var (
	ColorAccentLight                    = lipgloss.Color(theme.AccentLight)
	ColorSurface                        = lipgloss.Color(theme.Surface("surface"))
	ColorSurfaceElevated                = lipgloss.Color(theme.Surface("surfaceElevated"))
	ColorSelectionFill   lipgloss.Color = "#321c2d" // 16% --accent over --surface in sRGB
	ColorGraphHighlight                 = lipgloss.Color(theme.Hex("cyan"))
	ColorGraphCore                      = lipgloss.Color(theme.Semantic("corruption"))
)

// Base styles - reusable building blocks
var (
	// Text styles
	TextStyle = lipgloss.NewStyle().
		Foreground(ColorText)
)

// Component-specific styles with glassmorphism
var (
	// Header styles - glassmorphic bar with gradient accent
	HeaderStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorText).
			Background(ColorBgGlass).
			BorderStyle(lipgloss.NormalBorder()).
			BorderBottom(true).
			BorderForeground(ColorBorderGlow).
			Padding(0, 1)

	HeaderTitleStyle = lipgloss.NewStyle().
				Foreground(ColorAccentGlow).
				Bold(true)

	HeaderInfoStyle = lipgloss.NewStyle().
			Foreground(ColorTextSecondary)

	// Chat panel styles - no border, just padding
	ChatPanelStyle = lipgloss.NewStyle().
			Padding(0, 1)

	// Message styles - enhanced with glow effects
	UserMessageStyle = lipgloss.NewStyle().
				Foreground(ColorCyanLight).
				Bold(false)

	AssistantMessageStyle = lipgloss.NewStyle().
				Foreground(ColorAccentGlow)

	SystemMessageStyle = lipgloss.NewStyle().
				Foreground(ColorPurpleNeon).
				Italic(true)

	TimestampStyle = lipgloss.NewStyle().
			Foreground(ColorTextMuted).
			Width(6)

	// Input panel styles - glassmorphic with gradient border
	InputPromptStyle = lipgloss.NewStyle().
				Foreground(ColorAccentGlow).
				Bold(true)

	InputTextStyle = lipgloss.NewStyle().
			Foreground(ColorTextGlow)

	InputPlaceholderStyle = lipgloss.NewStyle().
				Foreground(ColorTextMuted).
				Italic(true)

	// Skills panel styles - enhanced with glassmorphism
	SkillsPanelStyle = lipgloss.NewStyle().
				Foreground(ColorTextMuted).
				Background(ColorBgGlass).
				BorderStyle(lipgloss.RoundedBorder()).
				BorderForeground(ColorBorderLight).
				Padding(1, 2).
				MarginTop(1)

	SkillNameStyle = lipgloss.NewStyle().
			Foreground(ColorAccentGlow).
			Bold(true)

	SkillExecutingStyle = lipgloss.NewStyle().
				Foreground(ColorWarning).
				Bold(true)

	SkillCompletedStyle = lipgloss.NewStyle().
				Foreground(ColorSuccess).
				Bold(true)

	SkillErrorStyle = lipgloss.NewStyle().
			Foreground(ColorError).
			Bold(true)

	// Status bar styles - minimal
	StatusBarStyle = lipgloss.NewStyle().
			Foreground(ColorTextMuted)

	StatusActiveStyle = lipgloss.NewStyle().
				Foreground(ColorSuccess)

	StatusStreamingStyle = lipgloss.NewStyle().
				Foreground(ColorWarning)

	// NSFW indicator - bold glowing effect
	NSFWStyle = lipgloss.NewStyle().
			Foreground(ColorCorrupt1).
			Background(ColorBgTertiary).
			Bold(true).
			Padding(0, 1)

	// Endpoint indicator - purple neon
	EndpointStyle = lipgloss.NewStyle().
			Foreground(ColorPurpleNeon).
			Bold(true)

	// Model indicator - cyan glow
	ModelStyle = lipgloss.NewStyle().
			Foreground(ColorCyanLight)

	// Function call display - minimal
	FunctionCallStyle = lipgloss.NewStyle().
				Foreground(ColorPurple).
				MarginLeft(2)

	FunctionNameStyle = lipgloss.NewStyle().
				Foreground(ColorPurple).
				Bold(true)

	FunctionArgsStyle = lipgloss.NewStyle().
				Foreground(ColorTextMuted)

	FunctionResultStyle = lipgloss.NewStyle().
				Foreground(ColorTextSecondary)
)

// MessageRoleStyle returns the appropriate style for a message role.
func MessageRoleStyle(role string) lipgloss.Style {
	switch role {
	case "user":
		return UserMessageStyle
	case "assistant":
		return AssistantMessageStyle
	case "system":
		return SystemMessageStyle
	default:
		return TextStyle
	}
}
