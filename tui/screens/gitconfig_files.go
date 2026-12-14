package screens

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/ecosystem"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/gitconfig"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/registry"
	"github.com/slouowzee/kapi/scaffold"
	"github.com/slouowzee/kapi/tui/styles"
)

// extraPaths lists the files each extra writes (see scaffold/extras.go),
// keyed by extras.File name plus "license" and "updates".
var extraPaths = map[string][]string{
	"license":       {"LICENSE"},
	"updates":       {filepath.Join(".github", "dependabot.yml"), "renovate.json"},
	"readme":        {"README.md"},
	"gitattributes": {".gitattributes"},
	"nvmrc":         {".nvmrc"},
	"security":      {"SECURITY.md"},
	"coc":           {"CODE_OF_CONDUCT.md"},
	"codeowners":    {"CODEOWNERS"},
	"release":       {filepath.Join(".github", "workflows", "release-please.yml")},
	"docker":        {"Dockerfile", "compose.yaml", ".dockerignore"},
	"devcontainer":  {filepath.Join(".devcontainer", "devcontainer.json")},
}

// ProjectFramework guesses the framework of the project in dir from its
// dependencies, else a generic project of eco.
func ProjectFramework(dir string, eco ecosystem.Ecosystem) registry.Framework {
	var fw registry.Framework
	switch eco {
	case ecosystem.ECOSYSTEM_PHP:
		fw = registry.Framework{ID: "vanilla-php", Name: "PHP project", Ecosystem: "php"}
	case ecosystem.ECOSYSTEM_JS, ecosystem.ECOSYSTEM_BOTH:
		fw = registry.Framework{ID: "vanilla-vite", Name: "JS project", Ecosystem: "js"}
	default:
		fw = registry.Framework{ID: "vanilla-vite", Name: "project", Ecosystem: "js"}
	}
	// NOTE: using the real framework keeps its favorites and suggestions.
	if detected, ok := registry.DetectProjectFramework(dir, fw.Ecosystem); ok {
		return detected
	}
	return fw
}

// detectExistingExtras maps each extra to its files already in dir.
func detectExistingExtras(dir string) map[string][]string {
	existing := map[string][]string{}
	for name, paths := range extraPaths {
		for _, p := range paths {
			if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
				existing[name] = append(existing[name], p)
			}
		}
	}
	return existing
}

// splitExisting turns off the selected extras whose files already exist and
// lists those files. README.md and .gitattributes are only written when
// missing, so they never clash.
func splitExisting(ex extras.Extras, existing map[string][]string) (kept extras.Extras, clashes []string) {
	kept = ex
	if kept.License != "" && len(existing["license"]) > 0 {
		kept.License = ""
		clashes = append(clashes, existing["license"]...)
	}
	if kept.Updates != "" && len(existing["updates"]) > 0 {
		kept.Updates = ""
		clashes = append(clashes, existing["updates"]...)
	}
	for _, f := range extras.Files {
		field := f.Field(&kept)
		if !*field || len(existing[f.Name]) == 0 {
			continue
		}
		*field = false
		if f.Name != "readme" && f.Name != "gitattributes" {
			clashes = append(clashes, existing[f.Name]...)
		}
	}
	return kept, clashes
}

func (m GitConfigModel) startProjectFiles() GitConfigModel {
	// NOTE: a repository without composer or JS lockfile gets no framework:
	// the JS-only and container files are then hidden.
	var fw registry.Framework
	if eco := ecosystem.Detect(m.dir); eco != ecosystem.ECOSYSTEM_NONE {
		fw = ProjectFramework(m.dir, eco)
	}
	m.filesFW = fw
	m.filesExisting = detectExistingExtras(m.dir)
	m.files = NewExtras(m.width, m.height, fw, extras.Extras{}).WithExisting(m.filesExisting)
	m.step = GITCFG_STEP_FILES
	return m
}

func (m GitConfigModel) handleFiles(msg tea.KeyMsg) (GitConfigModel, tea.Cmd) {
	m.files, _ = m.files.Update(msg)
	switch {
	case m.files.IsBack():
		m.files.ConsumeBack()
		m.step = GITCFG_STEP_MENU
		m.menuCursor = GITCFG_ACTION_FILES
	case m.files.Done():
		m.files.ConsumeDone()
		m.filesSelected = m.files.Extras()
		if _, clashes := splitExisting(m.filesSelected, m.filesExisting); len(clashes) > 0 {
			m.filesConflicts = clashes
			m.filesCursor = 0
			m.step = GITCFG_STEP_FILES_CONFIRM
			return m, nil
		}
		return m.runProjectFiles(m.filesSelected)
	}
	return m, nil
}

func (m GitConfigModel) handleFilesConfirm(msg tea.KeyMsg) (GitConfigModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.step = GITCFG_STEP_FILES
	case "up", "k":
		m.filesCursor = 0
	case "down", "j":
		m.filesCursor = 1
	case "enter":
		ex := m.filesSelected
		if m.filesCursor == 0 {
			ex, _ = splitExisting(ex, m.filesExisting)
		}
		return m.runProjectFiles(ex)
	}
	return m, nil
}

func (m GitConfigModel) runProjectFiles(ex extras.Extras) (GitConfigModel, tea.Cmd) {
	gitCfg := gitconfig.GitConfig{RemoteURL: m.remoteURL, RemoteHost: gitconfig.InferRemoteHost(m.remoteURL)}
	if _, err := os.Stat(filepath.Join(m.dir, ".github", "workflows")); err == nil {
		gitCfg.CI = ciChoiceGitHub
	}
	m.step = GITCFG_STEP_EXECUTING
	m.execMsg = "Writing project files..."
	return m, execProjectFilesCmd(m.dir, m.filesFW, packagemanager.DetectFromLockfile(m.dir), gitCfg, ex)
}

// execProjectFilesCmd writes ex into the existing project with the same
// steps as a new scaffold.
func execProjectFilesCmd(dir string, fw registry.Framework, pm packagemanager.PM, gitCfg gitconfig.GitConfig, ex extras.Extras) tea.Cmd {
	return func() tea.Msg {
		steps := scaffold.ExtraSteps(dir, fw, pm, gitCfg, ex)
		if len(steps) == 0 {
			return gitcfgExecMsg{successMsg: "Nothing to write."}
		}
		for _, s := range steps {
			if err := s.Fn(); err != nil {
				return gitcfgExecMsg{err: fmt.Errorf("%s: %w", s.Label, err)}
			}
		}
		return gitcfgExecMsg{successMsg: fmt.Sprintf("Project files written (%d).", len(steps))}
	}
}

func (m GitConfigModel) viewFilesConfirm() string {
	var sb strings.Builder
	sb.WriteString(styles.SelectedStyle.Render("  These files already exist:") + "\n")
	for _, f := range m.filesConflicts {
		sb.WriteString(styles.DimStyle.Render("    "+f) + "\n")
	}
	sb.WriteString("\n")
	for i, opt := range []string{"Skip them", "Overwrite them"} {
		if i == m.filesCursor {
			fmt.Fprintf(&sb, "%s%s\n", styles.CursorStyle.Render("    ❯❯ "), styles.SelectedStyle.Render(opt))
		} else {
			fmt.Fprintf(&sb, "       %s\n", styles.DimStyle.Render(opt))
		}
	}
	sb.WriteString("\n")
	sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [enter] confirm   [esc] back   [q] quit") + "\n")
	return sb.String()
}
