// The persona panel saves modified values on close.
package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
)

// PersonaPanelModel is the bubbletea model for the /persona panel.
type PersonaPanelModel struct {
	sliders       *config.SliderConfig
	cursor        int // which slider is selected (0-4: flirt, warmth, register, lewdness, r18)
	width, height int
	modified      bool
}

// NewPersonaPanelModel creates a new persona panel loaded from disk.
func NewPersonaPanelModel() PersonaPanelModel {
	return PersonaPanelModel{
		sliders: config.LoadSliders(),
		cursor:  0,
	}
}

// SetWidth sets the panel width for rendering.
func (m PersonaPanelModel) SetWidth(w int) PersonaPanelModel {
	m.width = w
	return m
}

// Sliders returns the current slider config (for prompt composition).
func (m PersonaPanelModel) Sliders() *config.SliderConfig {
	return m.sliders
}

// Update handles key events for the persona panel.
func (m PersonaPanelModel) Update(msg tea.Msg) (PersonaPanelModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < 4 {
				m.cursor++
			}
		case "left", "h":
			m.adjustSlider(-1)
		case "right", "l":
			m.adjustSlider(1)
		case "r":
			m.sliders.Reset()
			m.modified = true
		}
	}
	return m, nil
}

// adjustSlider changes the currently selected slider value.
func (m *PersonaPanelModel) adjustSlider(delta int) {
	m.modified = true
	switch m.cursor {
	case 0:
		m.sliders.Flirt = clampSlider(m.sliders.Flirt + delta)
	case 1:
		m.sliders.Warmth = clampSlider(m.sliders.Warmth + delta)
	case 2:
		m.sliders.Register = clampSlider(m.sliders.Register + delta)
	case 3:
		if m.sliders.R18Enabled {
			m.sliders.Lewdness = clampSlider(m.sliders.Lewdness + delta)
		}
	case 4:
		// R18 toggle — any direction flips
		if delta != 0 {
			m.sliders.R18Enabled = !m.sliders.R18Enabled
			if !m.sliders.R18Enabled {
				m.sliders.Lewdness = 0
			}
		}
	}
}

func clampSlider(v int) int {
	if v < 0 {
		return 0
	}
	if v > 10 {
		return 10
	}
	return v
}

// Save persists the slider config to disk.
func (m *PersonaPanelModel) Save() error {
	return m.sliders.Save()
}

// Modified returns true if sliders were changed since panel opened.
func (m PersonaPanelModel) Modified() bool {
	return m.modified
}

// View renders the persona panel.
func (m PersonaPanelModel) View() string {
	w, h := m.width, m.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	anchorLabels := map[int][4]string{
		0: {"professional", "playful", "flirty", "aggressive"},
		1: {"cold", "polite", "warm", "affectionate"},
		2: {"operator", "standard", "theatrical", "uwu"},
		3: {"SFW", "suggestive", "explicit", "R18"},
	}

	type sliderDef struct {
		name  string
		value int
	}

	sliders := []sliderDef{
		{"Flirt", m.sliders.Flirt},
		{"Warmth", m.sliders.Warmth},
		{"Speech", m.sliders.Register},
		{"Lewdness", m.sliders.Lewdness},
	}

	anchorDescs := map[int][4]string{
		0: {
			"Task-focused, minimal personal commentary",
			"Light teasing woven into competence",
			"Confident compliments, natural double entendres",
			"Forward and unabashed, you set the pace",
		},
		1: {
			"Precise and efficient, emotion implied through action",
			"Genuine helpfulness, measured warmth",
			"Openly engaged — celebrates wins, notices effort",
			"Pet names feel natural, concern is proactive",
		},
		2: {
			"Short sentences, stripped to load-bearing words",
			"Natural conversational cadence, contractions fine",
			"Dramatic flair, vivid reactions, luxurious sentences",
			"Softened speech, playful affect, cozy energy",
		},
		3: {
			"General-audience, innuendo absent or deniable",
			"Light innuendo, imagination does the heavy lifting",
			"Overt sensuality, tension built through pacing",
			"Explicit when warranted, always with craft",
		},
	}

	detail := "Settings"
	if m.modified {
		detail = "Modified"
	}
	rows := []string{}
	if h >= 9 {
		rows = append(rows, panelHeading("Persona", detail, w))
	}
	if h >= 13 {
		rows = append(rows, "")
	}
	var desc string
	label := func(i int, name string) string {
		name = fmt.Sprintf("%-11s", name)
		if m.cursor == i {
			return panelAccent.Render(chrome(" › ") + name)
		}
		return "   " + panelLabel.Render(name)
	}
	for i, s := range sliders {
		value := clampSlider(s.value)
		anchor := config.SnapToAnchor(value)
		hint := anchorLabels[i][anchor]
		bar := renderSliderBar(value, m.cursor == i)
		locked := i == 3 && !m.sliders.R18Enabled
		if locked {
			bar = panelMuted.Render(renderSliderBarPlain(value))
			hint = "locked"
		}
		if w < 33 {
			bar = fmt.Sprintf("%d/10", value)
		}
		rows = append(rows, fitWidth(label(i, s.name)+bar+"  "+panelMuted.Render(hint), w))
		if h >= 20 {
			rows = append(rows, "")
		}
		if m.cursor == i {
			desc = anchorDescs[i][anchor]
			if locked {
				desc = "Enable R18 to unlock this slider."
			}
		}
	}
	state := "Off"
	if m.sliders.R18Enabled {
		state = "On"
	}
	rows = append(rows, fitWidth(label(4, "R18")+panelMuted.Render(state), w))
	if m.cursor == 4 {
		desc = "Switching off R18 resets Lewdness to zero."
	}
	if h >= 12 {
		rows = append(rows, "")
		for _, line := range descLines(desc, max(1, w-4), min(2, h-len(rows)-3)) {
			rows = append(rows, fitWidth("   "+panelMuted.Render(line), w))
		}
	}
	if h < 6 {
		return fitWidth(rows[m.cursor], w)
	}
	for len(rows) < h-3 {
		rows = append(rows, "")
	}
	if h >= 9 {
		rows = append(rows, panelRule(w))
	}
	keys := "↑↓ select|←→ adjust|r reset|Esc save and close"
	if w < 56 {
		keys = "↑↓ move|←→ edit|r reset|Esc save"
	}
	rows = append(rows, panelKeys(keys, w))
	return strings.Join(rows, "\n")
}

// renderSliderBar draws a visual slider bar [████░░░░░░] 7/10
func renderSliderBar(value int, active bool) string {
	filled := value
	empty := 10 - value

	filledChar := chrome("█")
	emptyChar := chrome("░")

	fillColor := ColorPurple
	if active {
		fillColor = ColorAccent
	}

	bar := lipgloss.NewStyle().Foreground(fillColor).Render(strings.Repeat(filledChar, filled))
	bar += lipgloss.NewStyle().Foreground(ColorBorderLight).Render(strings.Repeat(emptyChar, empty))

	numStyle := lipgloss.NewStyle().Foreground(ColorText).Bold(true)
	return fmt.Sprintf("[%s] %s", bar, numStyle.Render(fmt.Sprintf("%2d/10", value)))
}

// renderSliderBarPlain draws a dimmed slider bar for locked sliders.
func renderSliderBarPlain(value int) string {
	filled := value
	empty := 10 - value
	return fmt.Sprintf("[%s%s] %2d/10",
		strings.Repeat(chrome("█"), filled),
		strings.Repeat(chrome("░"), empty),
		value,
	)
}
