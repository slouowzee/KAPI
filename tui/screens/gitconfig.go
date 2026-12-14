package screens

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/registry"
)

type GitConfigModel struct {
	width  int
	height int
	dir    string

	detecting bool
	step      gitcfgStep

	remoteURL string

	menuItems  []string
	menuCursor int

	inputURL    string
	inputURLPos int

	remoteMenuCursor int
	remoteRepoName   string
	remoteNamePos    int
	remoteIsPrivate  bool

	remoteProtocolCursor int
	remoteHTTPS          bool

	collabDetecting bool
	collabState     collabState
	collabQuestions []collabQuestion
	collabQIndex    int
	collabCursor    int

	ciCursor int
	ciChoice string

	signing signingFlow

	files          ExtrasModel
	filesFW        registry.Framework
	filesExisting  map[string][]string
	filesSelected  extras.Extras
	filesConflicts []string
	filesCursor    int

	lastMsg string
	lastErr error
	execMsg string

	scopes        config.TokenScopes
	scopesFetched bool

	backPressed bool
}

func NewGitConfig(width, height int, dir string) GitConfigModel {
	return GitConfigModel{
		width:     width,
		height:    height,
		dir:       dir,
		step:      GITCFG_STEP_DETECTING,
		detecting: true,
	}
}

func (m *GitConfigModel) SetSize(width, height int) {
	m.width = width
	m.height = height
}

func (m GitConfigModel) IsBack() bool { return m.backPressed }
func (m GitConfigModel) IsInputMode() bool {
	return m.step == GITCFG_STEP_REMOTE_INPUT || m.step == GITCFG_STEP_REMOTE_NAME_INPUT
}
func (m GitConfigModel) CIChoice() string { return m.ciChoice }

func (m *GitConfigModel) ConsumeBack() { m.backPressed = false }

func (m GitConfigModel) Init() tea.Cmd {
	return tea.Batch(detectGitConfigCmd(m.dir), fetchTokenScopesCmd())
}

func (m GitConfigModel) Update(msg tea.Msg) (GitConfigModel, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case gitcfgExecMsg:
		if msg.err != nil {
			m.lastErr = msg.err
			m.lastMsg = msg.err.Error()
		} else {
			m.lastErr = nil
			m.lastMsg = msg.successMsg
			if msg.newRemoteURL != "" {
				m.remoteURL = msg.newRemoteURL
				m.menuItems = buildGitCfgMenu(m.remoteURL)
			}
		}
		m.step = GITCFG_STEP_MENU

	case gitcfgSigningDetectionMsg, gitcfgKeyGenMsg, gitcfgKeyDeleteMsg, gitcfgSigningDoneMsg, gitcfgGithubPushDoneMsg:
		return m.updateSigning(msg)

	case gitcfgDetectionMsg:
		m.detecting = false
		if !msg.hasGit {
			m.step = GITCFG_STEP_NO_GIT
			return m, nil
		}
		m.remoteURL = msg.remoteURL
		m.menuItems = buildGitCfgMenu(m.remoteURL)
		m.step = GITCFG_STEP_MENU

	case gitcfgScopesMsg:
		if msg.err != nil {
			m.lastErr = msg.err
			m.lastMsg = msg.err.Error()
		}
		m.scopes = msg.scopes
		m.scopesFetched = true
		m.menuItems = buildGitCfgMenu(m.remoteURL)

	case gitcfgCollabDetectionMsg:
		m.collabDetecting = false
		m.collabState = msg.state
		m.collabQuestions = buildCollabQuestions(msg.state)
		m.step = GITCFG_STEP_COLLAB_CHECKLIST

	case tea.KeyMsg:
		if m.detecting || m.collabDetecting {
			break
		}
		switch m.step {
		case GITCFG_STEP_SIGNING_FLOW:
			return m.updateSigning(msg)
		case GITCFG_STEP_FILES:
			return m.handleFiles(msg)
		case GITCFG_STEP_FILES_CONFIRM:
			return m.handleFilesConfirm(msg)
		case GITCFG_STEP_REMOTE_MENU:
			return m.handleRemoteMenu(msg)
		case GITCFG_STEP_REMOTE_NAME_INPUT:
			return m.handleRemoteNameInput(msg)
		case GITCFG_STEP_REMOTE_PROTOCOL:
			return m.handleRemoteProtocol(msg)
		case GITCFG_STEP_REMOTE_INPUT:
			return m.handleURLInput(msg)
		case GITCFG_STEP_CONFIRM_CI:
			return m.handleCIMenu(msg)
		case GITCFG_STEP_COLLAB_CHECKLIST:
			return m.handleCollabChecklist(msg)
		case GITCFG_STEP_COLLAB_QUESTIONS:
			return m.handleCollabQuestion(msg)
		default:
			switch msg.String() {
			case "esc":
				switch m.step {
				case GITCFG_STEP_MENU, GITCFG_STEP_NO_GIT:
					m.backPressed = true
				default:
					m.clearMsg()
					m.step = GITCFG_STEP_MENU
				}
			case "up", "k":
				if m.step == GITCFG_STEP_MENU && m.menuCursor > 0 {
					m.menuCursor--
				}
			case "down", "j":
				if m.step == GITCFG_STEP_MENU && m.menuCursor < len(m.menuItems)-1 {
					m.menuCursor++
				}
			case "enter":
				return m.handleEnter()
			}
		}
	}

	return m, nil
}

func buildGitCfgMenu(remoteURL string) []string {
	remoteLabel := "Add remote URL"
	if remoteURL != "" {
		remoteLabel = "Change remote URL"
	}
	return []string{
		remoteLabel,
		"Prepare collaborative setup",
		"Generate CI/CD workflows",
		"Commit signing (this repository)",
		"Project files",
		"Back",
	}
}

func (m GitConfigModel) isActionDisabled(action int) bool {
	if !m.scopesFetched {
		return false
	}
	switch action {
	case GITCFG_ACTION_SIGNING:
		return !m.scopes.WriteSSHSigningKey && !m.scopes.WriteGPGKey
	}
	return false
}

func (m GitConfigModel) handleEnter() (GitConfigModel, tea.Cmd) {
	switch m.step {
	case GITCFG_STEP_MENU:
		if m.isActionDisabled(m.menuCursor) {
			return m, nil
		}
		switch m.menuCursor {
		case GITCFG_ACTION_REMOTE:
			m.lastMsg = ""
			m.lastErr = nil
			m.step = GITCFG_STEP_REMOTE_MENU
			m.remoteMenuCursor = 0
			m.inputURL = m.remoteURL
			m.inputURLPos = len([]rune(m.inputURL))
		case GITCFG_ACTION_COLLAB:
			m.lastMsg = ""
			m.lastErr = nil
			m.collabDetecting = true
			m.step = GITCFG_STEP_COLLAB_DETECTING
			return m, detectCollabStateCmd(m.dir)
		case GITCFG_ACTION_CI:
			m.lastMsg = ""
			m.lastErr = nil
			m.step = GITCFG_STEP_CONFIRM_CI
			m.ciCursor = 0
		case GITCFG_ACTION_SIGNING:
			m.clearMsg()
			var cmd tea.Cmd
			m.signing, cmd = newSigningFlow(m.dir, "local", m.scopes, false)
			m.step = GITCFG_STEP_SIGNING_FLOW
			return m, cmd
		case GITCFG_ACTION_FILES:
			m.clearMsg()
			return m.startProjectFiles(), nil
		case GITCFG_ACTION_BACK:
			m.backPressed = true
		}
	}
	return m, nil
}

func (m *GitConfigModel) clearMsg() {
	m.lastMsg = ""
	m.lastErr = nil
}

// updateSigning runs the signing flow and returns to the menu once it is over.
func (m GitConfigModel) updateSigning(msg tea.Msg) (GitConfigModel, tea.Cmd) {
	var cmd tea.Cmd
	m.signing, cmd = m.signing.Update(msg)
	if m.step == GITCFG_STEP_SIGNING_FLOW && m.signing.done() {
		m.step = GITCFG_STEP_MENU
		m.menuCursor = GITCFG_ACTION_SIGNING
		m.lastMsg, m.lastErr = m.signing.lastMsg, m.signing.lastErr
	}
	return m, cmd
}
