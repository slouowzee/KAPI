package screens

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/packages"
	"github.com/slouowzee/kapi/internal/preset"
	"github.com/slouowzee/kapi/internal/registry"
	"github.com/slouowzee/kapi/scaffold"
	"github.com/slouowzee/kapi/tui/styles"
)

type RecapSection int

const (
	RECAP_SECTION_FOLDER RecapSection = iota
	RECAP_SECTION_FRAMEWORK
	RECAP_SECTION_PACKAGES
	RECAP_SECTION_GIT
	RECAP_SECTION_EXTRAS
	RECAP_SECTION_PM
	RECAP_SECTION_CONFIRM
	RECAP_SECTION_SAVE_PRESET
	RECAP_SECTION_ABANDON
	// RECAP_SECTION_PREVIOUS is not a row: esc steps back to the previous
	// wizard screen instead of editing a section.
	RECAP_SECTION_PREVIOUS
)

type RecapModel struct {
	width  int
	height int

	dir       string
	framework registry.Framework
	pkgs      []packages.Package
	gitCfg    GitConfig
	pm        packagemanager.PM
	extras    extras.Extras

	cursor int

	checking bool
	issues   []scaffold.Issue

	done           bool
	backSection    RecapSection
	backPressed    bool
	abandonPressed bool
	abandonPending bool

	// naming is set while the preset name is typed.
	naming       bool
	presetName   string
	presetStatus string
	presetErr    bool

	// steps lists the planned steps while the preview is shown, nil otherwise.
	steps []scaffold.Step
}

type RecapSummary struct {
	Dir       string
	Framework registry.Framework
	Pkgs      []packages.Package
	GitCfg    GitConfig
	PM        packagemanager.PM
	Extras    extras.Extras
}

func NewRecap(width, height int, s RecapSummary) RecapModel {
	return RecapModel{
		width:     width,
		height:    height,
		dir:       s.Dir,
		framework: s.Framework,
		pkgs:      s.Pkgs,
		gitCfg:    s.GitCfg,
		pm:        s.PM,
		extras:    s.Extras,
		cursor:    int(RECAP_SECTION_CONFIRM),
		checking:  true,
	}
}

type preflightDoneMsg struct {
	issues []scaffold.Issue
}

type presetSavedMsg struct {
	name string
	err  error
}

// savePreset is a variable so tests do not write the user's config.
var savePreset = preset.Save

// runPreflight is a variable so tests do not depend on the machine's tools.
var runPreflight = scaffold.Preflight

// extrasPreflight is a variable for the same reason.
var extrasPreflight = scaffold.ExtrasPreflight

const preflightTimeout = 15 * time.Second

func (m *RecapModel) SetSize(width, height int) {
	m.width = width
	m.height = height
}

func (m RecapModel) Done() bool             { return m.done }
func (m *RecapModel) ConsumeDone()          { m.done = false }
func (m RecapModel) IsAbandoned() bool      { return m.abandonPressed }
func (m *RecapModel) ConsumeAbandon()       { m.abandonPressed = false }
func (m RecapModel) IsAbandonPending() bool { return m.abandonPending }
func (m RecapModel) IsInputMode() bool      { return m.naming }

func (m RecapModel) IsBack() bool { return m.backPressed }

func (m RecapModel) BackSection() RecapSection { return m.backSection }

func (m *RecapModel) ConsumeBack() { m.backPressed = false }

func (m RecapModel) Init() tea.Cmd {
	dir, fw, gitCfg, pm, withPackages, ex := m.dir, m.framework, m.gitCfg, m.pm, len(m.pkgs) > 0, m.extras
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), preflightTimeout)
		defer cancel()
		issues := runPreflight(ctx, dir, fw, gitCfg, pm, withPackages)
		return preflightDoneMsg{issues: append(issues, extrasPreflight(dir, fw, gitCfg, pm, ex)...)}
	}
}

// CanScaffold reports whether the checks are done and nothing blocks.
func (m RecapModel) CanScaffold() bool {
	return !m.checking && !scaffold.HasBlocking(m.issues)
}

func (m RecapModel) Update(msg tea.Msg) (RecapModel, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case preflightDoneMsg:
		m.checking = false
		m.issues = msg.issues

	case presetSavedMsg:
		m.presetErr = msg.err != nil
		if msg.err != nil {
			m.presetStatus = "Could not save the preset: " + msg.err.Error()
		} else {
			m.presetStatus = fmt.Sprintf("Saved preset %q: kapi new <dir> --preset %s", msg.name, msg.name)
		}

	case tea.KeyMsg:
		if m.naming {
			return m.updateNaming(msg)
		}
		if m.abandonPending {
			switch msg.String() {
			case "y", "Y":
				m.abandonPressed = true
			case "n", "N", "esc":
				m.abandonPending = false
			}
			break
		}

		// NOTE: the package manager row is skipped for PHP when moving, it
		// must not shorten the list: abandon stays reachable.
		maxCursor := int(RECAP_SECTION_ABANDON)

		switch msg.String() {
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
				if m.framework.Ecosystem == "php" && m.cursor == int(RECAP_SECTION_PM) {
					m.cursor--
				}
			}
		case "down", "j":
			if m.cursor < maxCursor {
				m.cursor++
				if m.framework.Ecosystem == "php" && m.cursor == int(RECAP_SECTION_PM) {
					m.cursor++
				}
			}
		case "enter":
			sec := RecapSection(m.cursor)
			switch sec {
			case RECAP_SECTION_CONFIRM:
				if m.CanScaffold() {
					m.done = true
				}
			case RECAP_SECTION_ABANDON:
				m.abandonPending = true
			case RECAP_SECTION_SAVE_PRESET:
				m.naming = true
				m.presetName = m.framework.ID
				m.presetStatus = ""
			default:
				m.backSection = sec
				m.backPressed = true
			}
		case "esc":
			m.backSection = RECAP_SECTION_PREVIOUS
			m.backPressed = true
		case "p":
			m.togglePreview()
		}
	}
	return m, nil
}

// togglePreview shows the steps the scaffold will run, in order, without
// running anything: Plan only builds them.
func (m *RecapModel) togglePreview() {
	if m.steps != nil {
		m.steps = nil
		return
	}
	m.steps = append([]scaffold.Step{}, scaffold.Plan(m.dir, m.framework, m.pkgs, m.gitCfg, m.pm, m.extras)...)
}

func (m RecapModel) updateNaming(msg tea.KeyMsg) (RecapModel, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.naming = false
	case tea.KeyBackspace:
		if r := []rune(m.presetName); len(r) > 0 {
			m.presetName = string(r[:len(r)-1])
		}
	case tea.KeyRunes:
		m.presetName += string(msg.Runes)
	case tea.KeyEnter:
		name := strings.TrimSpace(m.presetName)
		if !preset.ValidName(name) {
			m.presetStatus = "Use 1 to 40 letters, digits, '.', '_' or '-'."
			m.presetErr = true
			break
		}
		m.naming = false
		p := preset.From(preset.Selection{Framework: m.framework, Packages: m.pkgs, Git: m.gitCfg, PM: m.pm, Extras: m.extras})
		return m, func() tea.Msg { return presetSavedMsg{name: name, err: savePreset(name, p)} }
	}
	return m, nil
}

func (m RecapModel) View() string {
	var sb strings.Builder
	sb.WriteString("\n")
	sb.WriteString(styles.TitleStyle.Render("  Summary") + "\n")
	sb.WriteString(styles.DimStyle.Render("  Review your project configuration before scaffolding.") + "\n")
	sb.WriteString("\n")

	isPhp := m.framework.Ecosystem == "php"

	rows := []recapRow{
		{section: RECAP_SECTION_FOLDER, label: "Directory", value: truncatePath(m.dir)},
		{section: RECAP_SECTION_FRAMEWORK, label: "Framework", value: m.framework.Label()},
		{section: RECAP_SECTION_PACKAGES, label: "Packages", value: m.packagesValue()},
		{section: RECAP_SECTION_GIT, label: "Git", value: m.gitCfg.Summary()},
		{section: RECAP_SECTION_EXTRAS, label: "Extra files", value: m.extras.Summary()},
	}
	if !isPhp {
		rows = append(rows, recapRow{section: RECAP_SECTION_PM, label: "Package manager", value: pmDisplayLabel(m.pm)})
	}
	rows = append(rows,
		recapRow{section: RECAP_SECTION_CONFIRM, label: "", value: ""},
		recapRow{section: RECAP_SECTION_SAVE_PRESET, label: "", value: ""},
		recapRow{section: RECAP_SECTION_ABANDON, label: "", value: ""},
	)

	for _, row := range rows {
		isCursor := m.cursor == int(row.section)

		if row.section == RECAP_SECTION_CONFIRM {
			sb.WriteString("\n")
			sb.WriteString(m.renderIssues())
			if isCursor {
				fmt.Fprintf(&sb, "%s%s\n",
					styles.CursorStyle.Render("  ❯❯"),
					styles.SelectedStyle.Render(" Confirm and scaffold"),
				)
			} else {
				fmt.Fprintf(&sb, "      %s\n", styles.DimStyle.Render("Confirm and scaffold"))
			}
			continue
		}

		if row.section == RECAP_SECTION_SAVE_PRESET {
			switch {
			case m.naming:
				fmt.Fprintf(&sb, "%s%s%s\n",
					styles.CursorStyle.Render("  ❯❯"),
					styles.SelectedStyle.Render(" Preset name: "+m.presetName),
					styles.CursorStyle.Render("▌"),
				)
			case isCursor:
				fmt.Fprintf(&sb, "%s%s\n",
					styles.CursorStyle.Render("  ❯❯"),
					styles.SelectedStyle.Render(" Save as preset"),
				)
			default:
				fmt.Fprintf(&sb, "      %s\n", styles.DimStyle.Render("Save as preset"))
			}
			if m.presetStatus != "" {
				style := styles.SuccessStyle
				if m.presetErr {
					style = styles.ErrorStyle
				}
				sb.WriteString("      " + style.Render(m.presetStatus) + "\n")
			}
			continue
		}

		if row.section == RECAP_SECTION_ABANDON {
			if m.abandonPending {
				fmt.Fprintf(&sb, "%s%s\n",
					styles.CursorStyle.Render("  ❯❯"),
					styles.ErrorStyle.Render(" Abandon project? All data will be lost. [y] yes  [n / esc] cancel"),
				)
			} else if isCursor {
				fmt.Fprintf(&sb, "%s%s\n",
					styles.CursorStyle.Render("  ❯❯"),
					styles.DimStyle.Render(" Abandon and return to menu"),
				)
			} else {
				fmt.Fprintf(&sb, "      %s\n", styles.DimStyle.Render("Abandon and return to menu"))
			}
			continue
		}

		label := fmt.Sprintf("%-17s", row.label)
		if isCursor {
			val := row.value + styles.DimStyle.Render("  ✎ edit")
			fmt.Fprintf(&sb, "%s%s\n",
				styles.CursorStyle.Render("  ❯❯"),
				styles.SelectedStyle.Render(" "+label+val),
			)
		} else {
			fmt.Fprintf(&sb, "      %s%s\n",
				styles.MutedStyle.Render(label),
				styles.DimStyle.Render(row.value),
			)
		}
	}

	if m.steps != nil {
		// NOTE: the list is cut to the lines left above the hints (blank +
		// title, blank + hints) so the summary never scrolls off screen.
		shown := len(m.steps)
		if left := m.height - strings.Count(sb.String(), "\n") - 4; m.height > 0 && shown > left {
			shown = max(left-1, 0)
		}
		sb.WriteString("\n" + styles.SubtitleStyle.Render("  Steps that will run") + "\n")
		for i, step := range m.steps[:shown] {
			line := styles.DimStyle.Render(step.Label)
			if step.Cmd != nil {
				// Cmd steps hand the terminal over to the initializer.
				line += styles.DimStyle.Render(" (interactive)")
			}
			fmt.Fprintf(&sb, "  %s %s\n", styles.MutedStyle.Render(fmt.Sprintf("%2d.", i+1)), line)
		}
		if shown < len(m.steps) {
			sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("      … %d more", len(m.steps)-shown)) + "\n")
		}
	}

	sb.WriteString("\n")
	switch {
	case m.naming:
		sb.WriteString(styles.MutedStyle.Render("  [↵] save   [esc] cancel") + "\n")
	case m.abandonPending:
		sb.WriteString(styles.MutedStyle.Render("  [y] confirm abandon   [n / esc] cancel") + "\n")
	default:
		sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [↵] select / confirm   [p] preview   [esc] back   [q] quit") + "\n")
	}
	return sb.String()
}

func (m RecapModel) renderIssues() string {
	if m.checking {
		return styles.DimStyle.Render("  Checking prerequisites…") + "\n\n"
	}
	if len(m.issues) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, issue := range m.issues {
		if issue.Blocking {
			sb.WriteString(styles.ErrorStyle.Render("  ✗ "+issue.Message) + "\n")
		} else {
			sb.WriteString(styles.SubtitleStyle.Render("  ⚠ "+issue.Message) + "\n")
		}
	}
	if scaffold.HasBlocking(m.issues) {
		sb.WriteString(styles.DimStyle.Render("    Fix the issues above to continue.") + "\n")
	}
	return sb.String() + "\n"
}

type recapRow struct {
	section RecapSection
	label   string
	value   string
}

func (m RecapModel) packagesValue() string {
	if len(m.pkgs) == 0 {
		return "none"
	}
	names := make([]string, len(m.pkgs))
	for i, p := range m.pkgs {
		names[i] = p.Name
	}
	if len(names) > 3 {
		return strings.Join(names[:3], ", ") + fmt.Sprintf(" +%d more", len(names)-3)
	}
	return strings.Join(names, ", ")
}
