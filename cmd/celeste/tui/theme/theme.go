// Package theme exposes the canonical corrupted-theme color palette, embedded
// from colors.json. The JSON is synced from the corrupted-theme repo
// (src/data/colors.json) via `make sync-theme` so celeste-cli's corruption
// colors stay in lockstep with the theme instead of drifting from hardcoded
// hex literals (task 7aa133c9; the #49 color-drift fix is the motivation).
package theme

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"slices"
)

//go:embed colors.json
var colorsJSON []byte

// Colors is the parsed palette. Keys mirror corrupted-theme's colors.json.
type Colors struct {
	Surfaces      map[string]string `json:"surfaces"`
	ThemeColors   []string          `json:"themeColors"`
	Accents       []string          `json:"accents"`
	SchemaVersion string            `json:"schemaVersion"`
	Palette       map[string]string `json:"palette"`
	SemanticUse   map[string]string `json:"semanticUse"`
}

var palette Colors

func init() {
	if err := json.Unmarshal(colorsJSON, &palette); err != nil {
		// The JSON is embedded at build time and validated by tests; a parse
		// failure here means a corrupt sync, which we want to fail loudly.
		panic("theme: invalid embedded colors.json: " + err.Error())
	}
	if !palette.valid() {
		panic("theme: missing or incompatible 0.4.0 colors")
	}
}

// Hex returns the hex string for a palette key (e.g. "cyan"); "" if absent.
func Hex(key string) string { return palette.Palette[key] }

func (p Colors) valid() bool {
	if p.SchemaVersion != "1.1" || !slices.Equal(p.ThemeColors, []string{"magenta", "purple", "white"}) || !slices.Equal(p.Accents, []string{"cyan", "red"}) {
		return false
	}
	hex := regexp.MustCompile("^#[0-9a-fA-F]{6}$")
	for role, key := range map[string]string{"decoded": "white", "corruption": "magenta", "intimate": "purple", "corrupting": "magenta2", "void": "black", "system": "green"} {
		if p.SemanticUse[role] != key || !hex.MatchString(p.Palette[key]) {
			return false
		}
	}
	for _, key := range p.Accents {
		if !hex.MatchString(p.Palette[key]) {
			return false
		}
	}
	for _, key := range []string{"bg", "bgSecondary", "surface", "surfaceElevated", "checker"} {
		if !hex.MatchString(p.Surfaces[key]) {
			return false
		}
	}
	return true
}

func Surface(name string) string  { return palette.Surfaces[name] }
func Semantic(role string) string { return Hex(palette.SemanticUse[role]) }
