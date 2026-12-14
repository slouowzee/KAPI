package screens

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func (m GitConfigModel) handleCollabChecklist(msg tea.KeyMsg) (GitConfigModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.step = GITCFG_STEP_MENU
		m.menuCursor = GITCFG_ACTION_COLLAB
	case "enter":
		m.collabQIndex = 0
		m.collabCursor = 0
		m.step = GITCFG_STEP_COLLAB_QUESTIONS
	}
	return m, nil
}

func (m GitConfigModel) handleCollabQuestion(msg tea.KeyMsg) (GitConfigModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.collabQIndex = 0
		m.collabCursor = 0
		for i := range m.collabQuestions {
			m.collabQuestions[i].answer = nil
		}
		m.step = GITCFG_STEP_COLLAB_CHECKLIST
	case "up", "k":
		if m.collabCursor > 0 {
			m.collabCursor--
		}
	case "down", "j":
		if m.collabCursor < 1 {
			m.collabCursor++
		}
	case "enter":
		answer := m.collabCursor == 0 // 0 = Yes
		m.collabQuestions[m.collabQIndex].answer = &answer
		m.collabQIndex++
		m.collabCursor = 0

		if m.collabQIndex >= len(m.collabQuestions) {
			plan := planFromAnswers(m.collabQuestions)
			m.step = GITCFG_STEP_EXECUTING
			m.execMsg = "Setting up collaborative architecture..."
			return m, execGitCollabCmd(m.dir, plan)
		}
	}
	return m, nil
}

func (m GitConfigModel) handleRemoteMenu(msg tea.KeyMsg) (GitConfigModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.step = GITCFG_STEP_MENU
	case "up", "k":
		if m.remoteMenuCursor > 0 {
			m.remoteMenuCursor--
		}
	case "down", "j":
		if m.remoteMenuCursor < 2 {
			m.remoteMenuCursor++
		}
	case "enter":
		if m.remoteMenuCursor == 0 || m.remoteMenuCursor == 1 {
			if !m.scopes.Repo {
				return m, nil
			}
			m.remoteIsPrivate = (m.remoteMenuCursor == 0)
			m.remoteRepoName = filepath.Base(m.dir)
			m.remoteNamePos = len([]rune(m.remoteRepoName))
			m.step = GITCFG_STEP_REMOTE_NAME_INPUT
		} else {
			m.step = GITCFG_STEP_REMOTE_INPUT
			m.inputURL = m.remoteURL
			m.inputURLPos = len([]rune(m.inputURL))
		}
	}
	return m, nil
}

func (m GitConfigModel) handleRemoteNameInput(msg tea.KeyMsg) (GitConfigModel, tea.Cmd) {
	runes := []rune(m.remoteRepoName)
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.step = GITCFG_STEP_REMOTE_MENU
	case "enter":
		name := strings.TrimSpace(m.remoteRepoName)
		if name != "" {
			m.remoteRepoName = name
			m.remoteProtocolCursor = 0
			m.step = GITCFG_STEP_REMOTE_PROTOCOL
		}
	case "left":
		if m.remoteNamePos > 0 {
			m.remoteNamePos--
		}
	case "right":
		if m.remoteNamePos < len(runes) {
			m.remoteNamePos++
		}
	case "backspace":
		if m.remoteNamePos > 0 {
			m.remoteRepoName = string(append(runes[:m.remoteNamePos-1], runes[m.remoteNamePos:]...))
			m.remoteNamePos--
		}
	case "delete":
		if m.remoteNamePos < len(runes) {
			m.remoteRepoName = string(append(runes[:m.remoteNamePos], runes[m.remoteNamePos+1:]...))
		}
	default:
		if len(msg.Runes) > 0 {
			m.remoteRepoName = string(append(runes[:m.remoteNamePos], append(msg.Runes, runes[m.remoteNamePos:]...)...))
			m.remoteNamePos += len(msg.Runes)
		}
	}
	return m, nil
}

// handleRemoteProtocol lets the user pick SSH or HTTPS for the new GitHub
// remote before it is created.
func (m GitConfigModel) handleRemoteProtocol(msg tea.KeyMsg) (GitConfigModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.step = GITCFG_STEP_REMOTE_NAME_INPUT
	case "left", "up", "h", "k":
		m.remoteProtocolCursor = 0
	case "right", "down", "l", "j":
		m.remoteProtocolCursor = 1
	case "enter":
		m.remoteHTTPS = m.remoteProtocolCursor == 1
		m.step = GITCFG_STEP_EXECUTING
		m.execMsg = "Creating GitHub repository..."
		return m, execGithubCreateRepoCmd(m.remoteRepoName, m.remoteIsPrivate, m.remoteHTTPS, m.dir)
	}
	return m, nil
}

func (m GitConfigModel) handleURLInput(msg tea.KeyMsg) (GitConfigModel, tea.Cmd) {
	runes := []rune(m.inputURL)
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.step = GITCFG_STEP_REMOTE_MENU
	case "enter":
		url := strings.TrimSpace(m.inputURL)
		if url != "" {
			m.step = GITCFG_STEP_EXECUTING
			m.execMsg = "Applying remote..."
			return m, execGitRemoteSetCmd(m.dir, url)
		}
	case "left":
		if m.inputURLPos > 0 {
			m.inputURLPos--
		}
	case "right":
		if m.inputURLPos < len(runes) {
			m.inputURLPos++
		}
	case "backspace":
		if m.inputURLPos > 0 {
			m.inputURL = string(append(runes[:m.inputURLPos-1], runes[m.inputURLPos:]...))
			m.inputURLPos--
		}
	case "delete":
		if m.inputURLPos < len(runes) {
			m.inputURL = string(append(runes[:m.inputURLPos], runes[m.inputURLPos+1:]...))
		}
	default:
		if len(msg.Runes) > 0 {
			m.inputURL = string(append(runes[:m.inputURLPos], append(msg.Runes, runes[m.inputURLPos:]...)...))
			m.inputURLPos += len(msg.Runes)
		}
	}
	return m, nil
}

func (m GitConfigModel) handleCIMenu(msg tea.KeyMsg) (GitConfigModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.step = GITCFG_STEP_MENU
		m.menuCursor = GITCFG_ACTION_CI
	case "up", "k":
		if m.ciCursor > 0 {
			m.ciCursor--
		}
	case "down", "j":
		if m.ciCursor < len(ciOptions)-1 {
			m.ciCursor++
		}
	case "enter":
		switch m.ciCursor {
		case 0:
			m.ciChoice = ciChoiceGitHub
		case 1:
			m.ciChoice = ciChoiceGitLab
		case 2:
			m.ciChoice = ciChoiceNone
		}
		m.lastErr = nil
		m.lastMsg = fmt.Sprintf("%s workflows queued for generation.", ciOptions[m.ciCursor])
		m.step = GITCFG_STEP_MENU
		m.menuCursor = GITCFG_ACTION_CI
	}
	return m, nil
}
