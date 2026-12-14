package screens

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/tui/styles"
)

const signingGenSentinel = "__generate__"

var signingFormats = []string{"GPG", "SSH"}

// signingFlow turns commit signing on or off in one git scope and manages
// the signing keys of the machine. The Current project screen runs it with
// the local scope, Settings with the global scope and for the key manager.
// The flow is over once its step is back to GITCFG_STEP_MENU.
type signingFlow struct {
	dir    string
	scope  string // "local" or "global"
	scopes config.TokenScopes
	step   gitcfgStep

	signingDetecting      bool
	signingLocalActive    bool
	signingGlobalActive   bool
	signingGPGKeys        []string
	signingSSHKeys        []string
	signingGPGAvailable   bool
	signingSSHKeygenAvail bool
	signingFormat         string
	signingKey            string
	signingFormatCursor   int
	signingKeyCursor      int
	signingReturnToKey    bool

	manageFormat       string
	manageFormatCursor int
	manageListCursor   int
	manageKeyToDelete  string
	manageDeleteCursor int
	manageIsActiveFlow bool

	lastMsg string
	lastErr error
	execMsg string
}

// newSigningFlow starts on the signing state of scope, or on the key manager
// when manage is set.
func newSigningFlow(dir, scope string, scopes config.TokenScopes, manage bool) (signingFlow, tea.Cmd) {
	m := signingFlow{
		dir: dir, scope: scope, scopes: scopes,
		step: GITCFG_STEP_SIGNING_DETECTING, signingDetecting: true, manageIsActiveFlow: manage,
	}
	if manage {
		m.step = GITCFG_STEP_MANAGE_DETECTING
	}
	return m, detectGitSigningCmd(dir)
}

func (m signingFlow) done() bool { return m.step == GITCFG_STEP_MENU }

func (m *signingFlow) clearMsg() {
	m.lastMsg = ""
	m.lastErr = nil
}

// scopeActive reports whether signing is on in the flow's scope.
func (m signingFlow) scopeActive() bool {
	if m.scope == "global" {
		return m.signingGlobalActive
	}
	return m.signingLocalActive
}

func (m signingFlow) Update(msg tea.Msg) (signingFlow, tea.Cmd) {
	switch msg := msg.(type) {
	case gitcfgSigningDoneMsg:
		if msg.err != nil {
			m.lastErr = msg.err
			m.lastMsg = msg.err.Error()
			m.step = GITCFG_STEP_MENU
		} else {
			m.lastErr = nil
			m.lastMsg = msg.successMsg
			if m.step == GITCFG_STEP_SIGNING_PUSH_GITHUB {
				m.execMsg = "Pushing key to GitHub..."
				return m, execGithubPushKeyCmd(m.signingFormat, m.signingKey, "KAPI Signing Key")
			}
			m.step = GITCFG_STEP_MENU
		}

	case gitcfgGithubPushDoneMsg:
		if msg.err != nil {
			m.lastErr = msg.err
			m.lastMsg = msg.err.Error()
		} else {
			m.lastErr = nil
			if m.lastMsg != "" {
				m.lastMsg = m.lastMsg + " " + msg.successMsg
			} else {
				m.lastMsg = msg.successMsg
			}
		}
		if m.manageIsActiveFlow {
			m.step = GITCFG_STEP_MANAGE_LIST
		} else {
			m.step = GITCFG_STEP_MENU
		}

	case gitcfgSigningDetectionMsg:
		m.signingDetecting = false
		m.signingLocalActive = msg.localActive
		m.signingGlobalActive = msg.globalActive
		m.signingGPGKeys = msg.gpgKeys
		m.signingSSHKeys = msg.sshKeys
		m.signingGPGAvailable = msg.gpgAvailable
		m.signingSSHKeygenAvail = msg.sshKeygenAvailable
		if m.manageIsActiveFlow {
			if m.signingReturnToKey {
				m.signingReturnToKey = false
				m.manageListCursor = len(m.manageKeysList()) - 1
				m.step = GITCFG_STEP_MANAGE_LIST
			} else {
				m.step = GITCFG_STEP_MANAGE_FORMAT
			}
		} else {
			if m.signingReturnToKey {
				m.signingReturnToKey = false
				m.signingKeyCursor = 0
				m.step = GITCFG_STEP_SIGNING_KEY
			} else {
				m.step = GITCFG_STEP_SIGNING_STATUS
			}
		}

	case gitcfgKeyGenMsg:
		if msg.err != nil {
			m.lastErr = msg.err
			m.lastMsg = msg.err.Error()
			if m.manageIsActiveFlow {
				m.step = GITCFG_STEP_MANAGE_LIST
			} else {
				m.step = GITCFG_STEP_SIGNING_KEY
			}
			return m, nil
		}
		m.signingDetecting = true
		m.signingReturnToKey = true
		if m.manageIsActiveFlow {
			m.step = GITCFG_STEP_MANAGE_DETECTING
		} else {
			m.step = GITCFG_STEP_SIGNING_DETECTING
		}
		return m, detectGitSigningCmd(m.dir)

	case gitcfgKeyDeleteMsg:
		if msg.err != nil {
			m.lastErr = msg.err
			m.lastMsg = msg.err.Error()
			m.step = GITCFG_STEP_MANAGE_LIST
			return m, nil
		}
		m.lastMsg = "Key deleted successfully."
		m.lastErr = nil
		m.signingDetecting = true
		m.signingReturnToKey = true
		m.step = GITCFG_STEP_MANAGE_DETECTING
		return m, detectGitSigningCmd(m.dir)

	case tea.KeyMsg:
		if m.signingDetecting {
			break
		}
		switch m.step {
		case GITCFG_STEP_SIGNING_STATUS:
			return m.handleSigningStatus(msg)
		case GITCFG_STEP_SIGNING_FORMAT:
			return m.handleSigningFormat(msg)
		case GITCFG_STEP_SIGNING_KEY:
			return m.handleSigningKey(msg)
		case GITCFG_STEP_MANAGE_FORMAT:
			return m.handleManageFormat(msg)
		case GITCFG_STEP_MANAGE_LIST:
			return m.handleManageList(msg)
		case GITCFG_STEP_MANAGE_CONFIRM_DELETE:
			return m.handleManageConfirmDelete(msg)
		default:
			if msg.String() == "esc" {
				m.clearMsg()
				m.step = GITCFG_STEP_MENU
			}
		}
	}
	return m, nil
}

func (m signingFlow) signingKeys() []string {
	var keys []string
	if m.signingFormat == "ssh" {
		keys = append(keys, m.signingSSHKeys...)
	} else {
		keys = append(keys, m.signingGPGKeys...)
	}
	keys = append(keys, signingGenSentinel)
	return keys
}

func (m signingFlow) handleSigningStatus(msg tea.KeyMsg) (signingFlow, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.step = GITCFG_STEP_MENU
	case "enter":
		m.signingFormatCursor = 0
		m.step = GITCFG_STEP_SIGNING_FORMAT
	case "d":
		if m.scopeActive() {
			m.step = GITCFG_STEP_EXECUTING
			m.execMsg = "Disabling commit signing..."
			return m, execGitSigningDisableCmd(m.dir, m.scope)
		}
	}
	return m, nil
}

func (m signingFlow) handleSigningFormat(msg tea.KeyMsg) (signingFlow, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.step = GITCFG_STEP_SIGNING_STATUS
	case "up", "k":
		if m.signingFormatCursor > 0 {
			m.signingFormatCursor--
		}
	case "down", "j":
		if m.signingFormatCursor < len(signingFormats)-1 {
			m.signingFormatCursor++
		}
	case "enter":
		formatAvail := []bool{m.signingGPGAvailable, m.signingSSHKeygenAvail}
		if !formatAvail[m.signingFormatCursor] {
			return m, nil
		}
		if m.signingFormatCursor == 0 {
			m.signingFormat = "gpg"
		} else {
			m.signingFormat = "ssh"
		}
		m.signingKeyCursor = 0
		m.step = GITCFG_STEP_SIGNING_KEY
	}
	return m, nil
}

func (m signingFlow) handleSigningKey(msg tea.KeyMsg) (signingFlow, tea.Cmd) {
	keys := m.signingKeys()
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.step = GITCFG_STEP_SIGNING_FORMAT
	case "up", "k":
		if m.signingKeyCursor > 0 {
			m.signingKeyCursor--
		}
	case "down", "j":
		if m.signingKeyCursor < len(keys)-1 {
			m.signingKeyCursor++
		}
	case "enter":
		if len(keys) == 0 {
			break
		}
		selected := keys[m.signingKeyCursor]
		if selected == signingGenSentinel {
			return m, runKeyGenCmd(m.signingFormat)
		}
		m.signingKey = selected
		if (m.signingFormat == "ssh" && m.scopes.WriteSSHSigningKey) || (m.signingFormat == "gpg" && m.scopes.WriteGPGKey) {
			m.step = GITCFG_STEP_SIGNING_PUSH_GITHUB
			m.execMsg = "Configuring signing..."
			return m, execGitSigningCmd(m.dir, m.signingFormat, m.scope, m.signingKey)
		}
		m.step = GITCFG_STEP_EXECUTING
		m.execMsg = "Configuring commit signing..."
		return m, execGitSigningCmd(m.dir, m.signingFormat, m.scope, m.signingKey)
	}
	return m, nil
}

func (m signingFlow) handleManageFormat(msg tea.KeyMsg) (signingFlow, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.step = GITCFG_STEP_MENU
	case "up", "k":
		if m.manageFormatCursor > 0 {
			m.manageFormatCursor--
		}
	case "down", "j":
		if m.manageFormatCursor < len(signingFormats)-1 {
			m.manageFormatCursor++
		}
	case "enter":
		formatAvail := []bool{m.signingGPGAvailable, m.signingSSHKeygenAvail}
		if !formatAvail[m.manageFormatCursor] {
			return m, nil
		}
		if m.manageFormatCursor == 0 {
			m.manageFormat = "gpg"
		} else {
			m.manageFormat = "ssh"
		}
		m.manageListCursor = 0
		m.step = GITCFG_STEP_MANAGE_LIST
	}
	return m, nil
}

func (m signingFlow) manageKeysList() []string {
	var keys []string
	if m.manageFormat == "ssh" {
		keys = append(keys, m.signingSSHKeys...)
	} else {
		keys = append(keys, m.signingGPGKeys...)
	}
	keys = append(keys, signingGenSentinel)
	return keys
}

func (m signingFlow) handleManageList(msg tea.KeyMsg) (signingFlow, tea.Cmd) {
	keys := m.manageKeysList()
	switch msg.String() {
	case "esc":
		m.clearMsg()
		m.step = GITCFG_STEP_MANAGE_FORMAT
	case "up", "k":
		if m.manageListCursor > 0 {
			m.manageListCursor--
		}
	case "down", "j":
		if m.manageListCursor < len(keys)-1 {
			m.manageListCursor++
		}
	case "x", "delete":
		if len(keys) == 0 {
			break
		}
		selected := keys[m.manageListCursor]
		if selected != signingGenSentinel {
			m.manageKeyToDelete = selected
			m.manageDeleteCursor = 0
			m.step = GITCFG_STEP_MANAGE_CONFIRM_DELETE
		}
	case "enter":
		if len(keys) == 0 {
			break
		}
		selected := keys[m.manageListCursor]
		if selected == signingGenSentinel {
			return m, runKeyGenCmd(m.manageFormat)
		}
		if (m.manageFormat == "ssh" && m.scopes.WriteSSHSigningKey) || (m.manageFormat == "gpg" && m.scopes.WriteGPGKey) {
			m.step = GITCFG_STEP_MANAGE_PUSH_GITHUB
			m.execMsg = "Pushing key to GitHub..."
			return m, execGithubPushKeyCmd(m.manageFormat, selected, "KAPI Manage Key")
		}
		m.lastErr = errors.New("missing GitHub scope to push key")
		m.lastMsg = "Missing GitHub scope (requires write:ssh_signing_key or write:gpg_key)"
	}
	return m, nil
}

func (m signingFlow) handleManageConfirmDelete(msg tea.KeyMsg) (signingFlow, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.step = GITCFG_STEP_MANAGE_LIST
	case "up", "k":
		if m.manageDeleteCursor > 0 {
			m.manageDeleteCursor--
		}
	case "down", "j":
		if m.manageDeleteCursor < 1 {
			m.manageDeleteCursor++
		}
	case "enter":
		if m.manageDeleteCursor == 0 {
			m.step = GITCFG_STEP_MANAGE_LIST
			return m, nil
		}
		m.step = GITCFG_STEP_EXECUTING
		m.execMsg = "Deleting key..."
		return m, execGitKeyDeleteCmd(m.manageFormat, m.manageKeyToDelete)
	}
	return m, nil
}

// signingKeyLabel returns the display label for the key type based on format.
func signingKeyLabel(format string) string {
	if format == "ssh" {
		return "SSH public key"
	}
	return "GPG key fingerprint"
}

// renderKeyEntries renders a list of signing/manage key entries with cursor.
// genLabel is the label shown for the signingGenSentinel entry.
func renderKeyEntries(keys []string, cursor int, format, genLabel string) string {
	var sb strings.Builder
	for i, k := range keys {
		var display string
		if k == signingGenSentinel {
			sb.WriteString("\n")
			display = genLabel
		} else if format == "ssh" {
			display = filepath.Base(k)
		} else {
			display = k
			if len(display) > 16 {
				display = display[len(display)-16:]
			}
		}
		if i == cursor {
			fmt.Fprintf(&sb, "%s%s\n", styles.CursorStyle.Render("    ❯❯ "), styles.SelectedStyle.Render(display))
		} else {
			fmt.Fprintf(&sb, "       %s\n", styles.DimStyle.Render(display))
		}
	}
	return sb.String()
}

// renderFormatList renders the GPG/SSH format selector.
// cursor is the currently selected index, avail indicates which formats are available.
func renderFormatList(cursor int, avail []bool) string {
	var sb strings.Builder
	formatUnavail := []string{"(gpg not found in PATH)", "(ssh-keygen not found in PATH)"}
	for i, opt := range signingFormats {
		switch {
		case !avail[i] && i == cursor:
			fmt.Fprintf(&sb, "%s%s %s\n",
				styles.CursorStyle.Render("    ❯❯ "),
				styles.DimStyle.Render(opt),
				styles.DimStyle.Render(formatUnavail[i]),
			)
		case !avail[i]:
			fmt.Fprintf(&sb, "       %s %s\n",
				styles.DimStyle.Render(opt),
				styles.DimStyle.Render(formatUnavail[i]),
			)
		case i == cursor:
			fmt.Fprintf(&sb, "%s%s\n", styles.CursorStyle.Render("    ❯❯ "), styles.SelectedStyle.Render(opt))
		default:
			fmt.Fprintf(&sb, "       %s\n", styles.DimStyle.Render(opt))
		}
	}
	return sb.String()
}

func keyGenLabel(format string) string {
	if format == "ssh" {
		return "Generate a new SSH key  (ssh-keygen -t ed25519)"
	}
	return "Generate a new GPG key  (gpg --gen-key)"
}

func (m signingFlow) View() string {
	var sb strings.Builder
	if m.lastMsg != "" {
		if m.lastErr != nil {
			sb.WriteString(styles.ErrorStyle.Render("  ✗ "+m.lastMsg) + "\n")
		} else {
			sb.WriteString(styles.SuccessStyle.Render("  ✓ "+m.lastMsg) + "\n")
		}
		sb.WriteString("\n")
	}

	switch m.step {
	case GITCFG_STEP_EXECUTING, GITCFG_STEP_SIGNING_PUSH_GITHUB, GITCFG_STEP_MANAGE_PUSH_GITHUB:
		sb.WriteString(styles.DimStyle.Render("  "+m.execMsg) + "\n")
		sb.WriteString("\n")

	case GITCFG_STEP_SIGNING_DETECTING, GITCFG_STEP_MANAGE_DETECTING:
		sb.WriteString(styles.DimStyle.Render("  Detecting signing configuration...") + "\n")
		sb.WriteString("\n")

	case GITCFG_STEP_SIGNING_STATUS:
		sb.WriteString(styles.SelectedStyle.Render("  Commit signing — current state:") + "\n")
		sb.WriteString("\n")
		if m.signingLocalActive {
			sb.WriteString(styles.SuccessStyle.Render("  ✓ Local signing enabled") + "\n")
		} else {
			sb.WriteString(styles.DimStyle.Render("  ✗ Local signing disabled") + "\n")
		}
		if m.signingGlobalActive {
			sb.WriteString(styles.SuccessStyle.Render("  ✓ Global signing enabled") + "\n")
		} else {
			sb.WriteString(styles.DimStyle.Render("  ✗ Global signing disabled") + "\n")
		}
		sb.WriteString("\n")
		if m.signingGPGAvailable {
			sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("  GPG keys: %d", len(m.signingGPGKeys))) + "\n")
		} else {
			sb.WriteString(styles.DimStyle.Render("  GPG: not available (gpg not found in PATH)") + "\n")
		}
		if m.signingSSHKeygenAvail {
			sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("  SSH keys: %d", len(m.signingSSHKeys))) + "\n")
		} else {
			sb.WriteString(styles.DimStyle.Render("  SSH: not available (ssh-keygen not found in PATH)") + "\n")
		}
		sb.WriteString("\n")
		hints := "  [enter] configure " + m.scope + " signing"
		if m.scopeActive() {
			hints += "   [d] disable " + m.scope + " signing"
		}
		sb.WriteString(styles.MutedStyle.Render(hints+"   [esc] back   [q] quit") + "\n")

	case GITCFG_STEP_SIGNING_FORMAT:
		sb.WriteString(styles.SelectedStyle.Render("  Signing format:") + "\n")
		sb.WriteString(renderFormatList(m.signingFormatCursor, []bool{m.signingGPGAvailable, m.signingSSHKeygenAvail}))
		sb.WriteString("\n")
		sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [enter] select   [esc] back   [q] quit") + "\n")

	case GITCFG_STEP_SIGNING_KEY:
		sb.WriteString(styles.SelectedStyle.Render("  Select "+signingKeyLabel(m.signingFormat)+":") + "\n")
		sb.WriteString(renderKeyEntries(m.signingKeys(), m.signingKeyCursor, m.signingFormat, keyGenLabel(m.signingFormat)))
		sb.WriteString("\n")
		sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [enter] select/generate   [esc] back   [q] quit") + "\n")

	case GITCFG_STEP_MANAGE_FORMAT:
		sb.WriteString(styles.SelectedStyle.Render("  Manage keys - Format:") + "\n")
		sb.WriteString(renderFormatList(m.manageFormatCursor, []bool{m.signingGPGAvailable, m.signingSSHKeygenAvail}))
		sb.WriteString("\n")
		sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [enter] select   [esc] back   [q] quit") + "\n")

	case GITCFG_STEP_MANAGE_LIST:
		sb.WriteString(styles.SelectedStyle.Render("  Manage "+signingKeyLabel(m.manageFormat)+"s:") + "\n")
		sb.WriteString(renderKeyEntries(m.manageKeysList(), m.manageListCursor, m.manageFormat, keyGenLabel(m.manageFormat)))
		sb.WriteString("\n")
		sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [enter] push to github/generate   [x] delete key   [esc] back   [q] quit") + "\n")

	case GITCFG_STEP_MANAGE_CONFIRM_DELETE:
		sb.WriteString(styles.ErrorStyle.Render("  Are you sure you want to delete this key from your machine?") + "\n")
		label := m.manageKeyToDelete
		if m.manageFormat == "ssh" {
			label = filepath.Base(label)
		}
		display := label
		if m.manageFormat == "gpg" && len(label) > 16 {
			display = label[len(label)-16:]
		}
		sb.WriteString(styles.DimStyle.Render("    "+display) + "\n\n")

		for i, opt := range []string{"No, keep it", "Yes, delete it"} {
			if i == m.manageDeleteCursor {
				fmt.Fprintf(&sb, "%s%s\n", styles.CursorStyle.Render("    ❯❯ "), styles.SelectedStyle.Render(opt))
			} else {
				fmt.Fprintf(&sb, "       %s\n", styles.DimStyle.Render(opt))
			}
		}
		sb.WriteString("\n")
		sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [enter] select   [esc] back   [q] quit") + "\n")
	}
	return sb.String()
}
