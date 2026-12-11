package screens

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/registry"
	"github.com/slouowzee/kapi/scaffold"
	"github.com/slouowzee/kapi/tui/styles"
)

const (
	extrasRowLicense = iota
	extrasRowUpdates
	extrasRowFirstFile
)

type ExtrasModel struct {
	width  int
	height int

	files  []extras.File
	ex     extras.Extras
	cursor int
	// existing maps an extra to its files already in the project; set when
	// the files go into an existing project instead of a new one.
	existing map[string][]string

	done        bool
	backPressed bool
}

// NewExtras opens the optional files of a project using fw, preselecting
// ex; files that do not apply to fw are hidden and turned off.
func NewExtras(width, height int, fw registry.Framework, ex extras.Extras) ExtrasModel {
	m := ExtrasModel{width: width, height: height, ex: ex}
	for _, f := range extras.Files {
		if (f.JSOnly && fw.Ecosystem != "js") || (f.Container && !scaffold.DockerSupported(fw.ID)) {
			*f.Field(&m.ex) = false
			continue
		}
		m.files = append(m.files, f)
	}
	return m
}

// WithExisting marks the extras whose files already exist in the project.
func (m ExtrasModel) WithExisting(existing map[string][]string) ExtrasModel {
	m.existing = existing
	return m
}

func (m *ExtrasModel) SetSize(width, height int) {
	m.width = width
	m.height = height
}

func (m ExtrasModel) Extras() extras.Extras { return m.ex }
func (m ExtrasModel) Done() bool            { return m.done }
func (m *ExtrasModel) ConsumeDone()         { m.done = false }
func (m ExtrasModel) IsBack() bool          { return m.backPressed }
func (m *ExtrasModel) ConsumeBack()         { m.backPressed = false }

func (m ExtrasModel) Init() tea.Cmd { return nil }

func (m ExtrasModel) lastRow() int { return extrasRowFirstFile + len(m.files) - 1 }

func (m ExtrasModel) Update(msg tea.Msg) (ExtrasModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			m.backPressed = true
		case "enter":
			m.done = true
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < m.lastRow() {
				m.cursor++
			}
		case "left", "h":
			m.change(-1)
		case "right", "l", " ":
			m.change(1)
		}
	}
	return m, nil
}

// change cycles the choice rows and toggles the file rows.
func (m *ExtrasModel) change(delta int) {
	switch m.cursor {
	case extrasRowLicense:
		m.ex.License = cycle(extras.Licenses, m.ex.License, delta)
	case extrasRowUpdates:
		m.ex.Updates = cycle(extras.Updates, m.ex.Updates, delta)
	default:
		field := m.files[m.cursor-extrasRowFirstFile].Field(&m.ex)
		*field = !*field
	}
}

func cycle(choices []string, current string, delta int) string {
	i := 0
	for j, c := range choices {
		if c == current {
			i = j
		}
	}
	return choices[clamp(i+delta, 0, len(choices)-1)]
}

func (m ExtrasModel) View() string {
	var sb strings.Builder
	sb.WriteString("\n")
	sb.WriteString(styles.TitleStyle.Render("  Extra files") + "\n")
	if m.existing != nil {
		sb.WriteString(styles.DimStyle.Render("  Files added to the current project; \"exists\" marks the ones already there.") + "\n\n")
	} else {
		sb.WriteString(styles.DimStyle.Render("  Optional files written before the initial commit.") + "\n\n")
	}

	choiceRow := func(row int, key, label string, choices []string, current string, name func(string) string) {
		var opts []string
		for _, c := range choices {
			switch {
			case c == current && m.cursor == row:
				opts = append(opts, styles.SelectedStyle.Render(name(c)))
			case c == current:
				opts = append(opts, styles.SubtitleStyle.Render(name(c)))
			default:
				opts = append(opts, styles.DimStyle.Render(name(c)))
			}
		}
		sb.WriteString(m.prefix(row, fmt.Sprintf("%-14s", label)) + strings.Join(opts, styles.DimStyle.Render("  ·  ")) + m.existsTag(key) + "\n")
	}
	choiceRow(extrasRowLicense, "license", "License", extras.Licenses, m.ex.License, extras.LicenseLabel)
	choiceRow(extrasRowUpdates, "updates", "Dep. updates", extras.Updates, m.ex.Updates, extras.UpdatesLabel)
	sb.WriteString("\n")

	for i, f := range m.files {
		row := extrasRowFirstFile + i
		box := styles.DimStyle.Render("[ ]")
		if *f.Field(&m.ex) {
			box = styles.SuccessStyle.Render("[✓]")
		}
		sb.WriteString(m.prefix(row, box+" ") + m.label(row, f.Label) + m.existsTag(f.Name) + "\n")
	}

	sb.WriteString("\n")
	sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [←→ / space] change   [↵] confirm   [esc] back   [q] quit") + "\n")
	return sb.String()
}

func (m ExtrasModel) prefix(row int, text string) string {
	if m.cursor == row {
		return styles.CursorStyle.Render("  ❯❯") + " " + styles.SelectedStyle.Render(text)
	}
	return "      " + styles.MutedStyle.Render(text)
}

func (m ExtrasModel) existsTag(name string) string {
	if len(m.existing[name]) == 0 {
		return ""
	}
	return styles.SubtitleStyle.Render("  exists")
}

func (m ExtrasModel) label(row int, text string) string {
	if m.cursor == row {
		return styles.SelectedStyle.Render(text)
	}
	return styles.DimStyle.Render(text)
}
