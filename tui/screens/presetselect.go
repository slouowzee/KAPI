package screens

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/preset"
	"github.com/slouowzee/kapi/tui/styles"
)

type presetChoice struct {
	name    string
	summary string
	// usable is false when the preset names a framework kapi no longer knows.
	usable bool
}

type PresetSelectModel struct {
	width  int
	height int

	choices []presetChoice
	cursor  int

	done        bool
	backPressed bool
}

func NewPresetSelect(width, height int) PresetSelectModel {
	cfg, _ := config.Load()
	names := make([]string, 0, len(cfg.Presets))
	for name := range cfg.Presets {
		names = append(names, name)
	}
	sort.Strings(names)

	m := PresetSelectModel{width: width, height: height}
	for _, name := range names {
		m.choices = append(m.choices, newPresetChoice(name, cfg.Presets[name]))
	}
	return m
}

func newPresetChoice(name string, p config.Preset) presetChoice {
	summary, err := preset.Summary(p)
	if err != nil {
		return presetChoice{name: name, summary: err.Error()}
	}
	return presetChoice{name: name, summary: summary, usable: true}
}

func (m *PresetSelectModel) SetSize(width, height int) {
	m.width = width
	m.height = height
}

func (m PresetSelectModel) Done() bool    { return m.done }
func (m *PresetSelectModel) ConsumeDone() { m.done = false }
func (m PresetSelectModel) IsBack() bool  { return m.backPressed }
func (m *PresetSelectModel) ConsumeBack() { m.backPressed = false }

// Selected returns the name of the chosen preset.
func (m PresetSelectModel) Selected() string {
	if m.cursor >= len(m.choices) {
		return ""
	}
	return m.choices[m.cursor].name
}

func (m PresetSelectModel) Init() tea.Cmd { return nil }

func (m PresetSelectModel) Update(msg tea.Msg) (PresetSelectModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			m.backPressed = true
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.choices)-1 {
				m.cursor++
			}
		case "enter":
			if m.cursor < len(m.choices) && m.choices[m.cursor].usable {
				m.done = true
			}
		}
	}
	return m, nil
}

func (m PresetSelectModel) View() string {
	var sb strings.Builder
	sb.WriteString("\n")
	sb.WriteString(styles.TitleStyle.Render("  Presets") + "\n")
	sb.WriteString(styles.DimStyle.Render("  Pick a preset, then the directory: you land on the summary.") + "\n\n")

	if len(m.choices) == 0 {
		sb.WriteString(styles.DimStyle.Render("  No preset saved yet: use \"Save as preset\" on the summary.") + "\n")
	}
	for i, c := range m.choices {
		label := fmt.Sprintf("%-20s", c.name)
		summary := c.summary
		if !c.usable {
			summary = styles.ErrorStyle.Render(summary)
		}
		if i == m.cursor {
			fmt.Fprintf(&sb, "%s%s%s\n",
				styles.CursorStyle.Render("  ❯❯"),
				styles.SelectedStyle.Render(" "+label),
				styles.DimStyle.Render(summary),
			)
		} else {
			fmt.Fprintf(&sb, "      %s%s\n", styles.MutedStyle.Render(label), styles.DimStyle.Render(summary))
		}
	}

	sb.WriteString("\n")
	sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [↵] select   [esc] back   [q] quit") + "\n")
	sb.WriteString(styles.DimStyle.Render("  Remove one with kapi preset rm <name>.") + "\n")
	return sb.String()
}
