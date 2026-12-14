package screens

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/cli"
	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/preset"
	"github.com/slouowzee/kapi/tui/styles"
)

type settingsStep int

const (
	SettingsStepMenu settingsStep = iota
	SettingsStepPM
	SettingsStepToken
	SettingsStepIdentity
	SettingsStepSigning
	SettingsStepList
)

const (
	settingsItemPM = iota
	settingsItemToken
	settingsItemGitlabToken
	settingsItemIdentity
	settingsItemSigning
	settingsItemKeys
	settingsItemFrozen
	settingsItemFavorites
	settingsItemPresets
	settingsItemCount
)

// settingsSections titles the group of menu items starting at each index.
var settingsSections = map[int]string{
	settingsItemPM:       "General",
	settingsItemToken:    "Accounts",
	settingsItemIdentity: "Git",
	settingsItemFrozen:   "Saved data",
}

var settingsItemNames = [settingsItemCount]string{
	"Package manager", "GitHub token", "GitLab token",
	"Identity", "Commit signing", "Signing keys",
	"Frozen versions", "Favorites", "Presets",
}

// gitGlobal runs `git config --global args...`; a variable so tests never
// touch the user's ~/.gitconfig.
var gitGlobal = func(args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"config", "--global"}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

type settingsGitMsg struct {
	name, email string
	signing     bool
}

func loadGitGlobalCmd() tea.Cmd {
	return func() tea.Msg {
		name, _ := gitGlobal("user.name")
		email, _ := gitGlobal("user.email")
		signing, _ := gitGlobal("commit.gpgsign")
		return settingsGitMsg{name: name, email: email, signing: signing == "true"}
	}
}

type settingsIdentitySavedMsg struct{ err error }

func saveIdentityCmd(name, email string) tea.Cmd {
	return func() tea.Msg {
		for _, kv := range [][2]string{{"user.name", name}, {"user.email", email}} {
			if kv[1] == "" {
				// NOTE: --unset fails when the key is already unset.
				_, _ = gitGlobal("--unset", kv[0])
				continue
			}
			if _, err := gitGlobal(kv[0], kv[1]); err != nil {
				return settingsIdentitySavedMsg{err: fmt.Errorf("set %s: %w", kv[0], err)}
			}
		}
		return settingsIdentitySavedMsg{}
	}
}

// settingsEntry is one removable row of a saved-data list: a frozen version,
// a favorite package or a preset.
type settingsEntry struct {
	group, name, detail string
}

func settingsEntries(cfg config.Config, item int) []settingsEntry {
	var out []settingsEntry
	switch item {
	case settingsItemFrozen:
		for _, reg := range slices.Sorted(maps.Keys(cfg.FreezeVersionPackages)) {
			for _, p := range cfg.FreezeVersionPackages[reg] {
				detail := p.Version
				if p.Note != "" {
					detail += " — " + p.Note
				}
				out = append(out, settingsEntry{group: reg, name: p.Name, detail: detail})
			}
		}
	case settingsItemFavorites:
		for _, fw := range slices.Sorted(maps.Keys(cfg.Favorites)) {
			for _, p := range cfg.Favorites[fw] {
				out = append(out, settingsEntry{group: fw, name: p.Name, detail: p.Description})
			}
		}
	case settingsItemPresets:
		for _, name := range slices.Sorted(maps.Keys(cfg.Presets)) {
			summary, err := preset.Summary(cfg.Presets[name])
			if err != nil {
				summary = err.Error()
			}
			out = append(out, settingsEntry{name: name, detail: summary})
		}
	}
	return out
}

type settingsEntryRemovedMsg struct {
	name string
	err  error
}

func removeSettingsEntryCmd(item int, e settingsEntry) tea.Cmd {
	return func() tea.Msg {
		err := config.Update(func(cfg *config.Config) error {
			switch item {
			case settingsItemFrozen:
				cfg.RemoveFrozen(e.group, e.name)
			case settingsItemFavorites:
				favs := slices.DeleteFunc(cfg.Favorites[e.group], func(p config.FavoritePackage) bool { return p.Name == e.name })
				if len(favs) == 0 {
					delete(cfg.Favorites, e.group)
				} else {
					cfg.Favorites[e.group] = favs
				}
			case settingsItemPresets:
				delete(cfg.Presets, e.name)
			}
			return nil
		})
		return settingsEntryRemovedMsg{name: e.name, err: err}
	}
}

func saveTokenCmd(gitlab bool, token string) tea.Cmd {
	return func() tea.Msg {
		err := config.Update(func(cfg *config.Config) error {
			if gitlab {
				cfg.GitlabToken = token
			} else {
				cfg.GithubToken = token
			}
			return nil
		})
		return settingsTokenSavedMsg{err: err, cleared: token == "", gitlab: gitlab}
	}
}

type settingsTokenSavedMsg struct {
	err     error
	cleared bool
	gitlab  bool
}

type settingsSavedMsg struct{ err error }
type settingsInstalledPMsMsg struct{ pms []packagemanager.PM }

func detectInstalledPMsCmd() tea.Cmd {
	return func() tea.Msg {
		return settingsInstalledPMsMsg{pms: packagemanager.DetectInstalled()}
	}
}

func savePMCmd(pm packagemanager.PM) tea.Cmd {
	return func() tea.Msg {
		err := config.Update(func(cfg *config.Config) error {
			cfg.PackageManager = pm.String()
			return nil
		})
		return settingsSavedMsg{err: err}
	}
}

type SettingsModel struct {
	width  int
	height int

	step settingsStep

	currentPM packagemanager.PM

	menuCursor   int
	savedToken   string
	tokenInput   string
	tokenFromEnv bool

	savedGitlabToken   string
	gitlabTokenFromEnv bool
	// editingGitlab is set while the token input edits the GitLab token.
	editingGitlab bool

	installedPMs []packagemanager.PM
	pmsDetected  bool

	pmCursor int

	scopes        config.TokenScopes
	scopesErr     error
	scopesFetched bool

	gitName, gitEmail string
	gitSigning        bool
	gitLoaded         bool
	identityInput     [2]string
	identityField     int

	signing signingFlow

	cfg        config.Config
	listItem   int
	entries    []settingsEntry
	listCursor int
	// confirmRemove is set by a first [x]: a second one removes the entry.
	confirmRemove bool

	lastMsg string
	lastErr error

	backPressed bool
}

func NewSettings(width, height int) SettingsModel {
	cfg, err := config.Load()
	m := SettingsModel{
		width:        width,
		height:       height,
		step:         SettingsStepMenu,
		currentPM:    packagemanager.Parse(cfg.PackageManager),
		savedToken:   cfg.GithubToken,
		tokenFromEnv: os.Getenv("GITHUB_TOKEN") != "",

		savedGitlabToken:   cfg.GitlabToken,
		gitlabTokenFromEnv: os.Getenv("GITLAB_TOKEN") != "",
		cfg:                cfg,
	}
	// NOTE: writing to stderr would corrupt the alternate screen.
	if err != nil {
		m.lastErr = err
		m.lastMsg = "Could not load config: " + err.Error()
	}
	return m
}

func (m *SettingsModel) SetSize(width, height int) {
	m.width = width
	m.height = height
}

func (m SettingsModel) IsBack() bool                 { return m.backPressed }
func (m *SettingsModel) ConsumeBack()                { m.backPressed = false }
func (m SettingsModel) CurrentPM() packagemanager.PM { return m.currentPM }

// IsInputMode reports whether the user is typing, so q must not quit.
func (m SettingsModel) IsInputMode() bool {
	return m.step == SettingsStepToken || m.step == SettingsStepIdentity
}

func (m SettingsModel) Init() tea.Cmd {
	return tea.Batch(detectInstalledPMsCmd(), fetchTokenScopesCmd(), loadGitGlobalCmd())
}

func (m SettingsModel) Update(msg tea.Msg) (SettingsModel, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case settingsInstalledPMsMsg:
		m.installedPMs = msg.pms
		m.pmsDetected = true
		m.pmCursor = m.pmCursorFor(m.currentPM)

	case settingsSavedMsg:
		if msg.err != nil {
			m.lastErr = msg.err
			m.lastMsg = "Failed to save: " + msg.err.Error()
		} else {
			m.lastErr = nil
			if m.currentPM == packagemanager.None {
				m.lastMsg = "Preference cleared."
			} else {
				m.lastMsg = "Saved."
			}
		}
		m.step = SettingsStepMenu

	case gitcfgScopesMsg:
		m.scopes, m.scopesErr, m.scopesFetched = msg.scopes, msg.err, true

	case settingsGitMsg:
		m.gitName, m.gitEmail, m.gitSigning, m.gitLoaded = msg.name, msg.email, msg.signing, true

	case settingsIdentitySavedMsg:
		m.step = SettingsStepMenu
		if msg.err != nil {
			m.lastErr = msg.err
			m.lastMsg = "Failed to save: " + msg.err.Error()
			return m, loadGitGlobalCmd()
		}
		m.lastErr = nil
		m.lastMsg = "Git identity saved."
		m.gitName, m.gitEmail = m.identityInput[0], m.identityInput[1]

	case settingsEntryRemovedMsg:
		if msg.err != nil {
			m.lastErr = msg.err
			m.lastMsg = "Failed to remove: " + msg.err.Error()
			break
		}
		m.lastErr = nil
		m.lastMsg = "Removed " + msg.name + "."
		if cfg, err := config.Load(); err == nil {
			m.cfg = cfg
		}
		m.entries = settingsEntries(m.cfg, m.listItem)
		m.listCursor = clamp(m.listCursor, 0, max(len(m.entries)-1, 0))

	case gitcfgSigningDetectionMsg, gitcfgKeyGenMsg, gitcfgKeyDeleteMsg, gitcfgSigningDoneMsg, gitcfgGithubPushDoneMsg:
		return m.updateSigning(msg)

	case settingsTokenSavedMsg:
		m.step = SettingsStepMenu
		host := "GitHub"
		if msg.gitlab {
			host = "GitLab"
		}
		switch {
		case msg.err != nil:
			m.lastErr = msg.err
			m.lastMsg = "Failed to save: " + msg.err.Error()
		case msg.cleared:
			m.lastErr = nil
			m.lastMsg = host + " token removed."
		default:
			m.lastErr = nil
			m.lastMsg = host + " token saved."
		}
		if !msg.gitlab && msg.err == nil {
			m.scopesFetched = false
			return m, fetchTokenScopesCmd()
		}

	case tea.KeyMsg:
		switch m.step {
		case SettingsStepMenu:
			return m.handleMenuKey(msg)
		case SettingsStepPM:
			return m.handlePMKey(msg)
		case SettingsStepToken:
			return m.handleTokenKey(msg)
		case SettingsStepIdentity:
			return m.handleIdentityKey(msg)
		case SettingsStepSigning:
			return m.updateSigning(msg)
		case SettingsStepList:
			return m.handleListKey(msg)
		}
	}

	return m, nil
}

func (m SettingsModel) handleMenuKey(msg tea.KeyMsg) (SettingsModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.backPressed = true
	case "up", "k":
		if m.menuCursor > 0 {
			m.menuCursor--
		}
	case "down", "j":
		if m.menuCursor < settingsItemCount-1 {
			m.menuCursor++
		}
	case "enter":
		switch m.menuCursor {
		case settingsItemPM:
			if !m.pmsDetected {
				break
			}
			m.lastMsg = ""
			m.lastErr = nil
			m.pmCursor = m.pmCursorFor(m.currentPM)
			m.step = SettingsStepPM
		case settingsItemToken, settingsItemGitlabToken:
			m.lastMsg = ""
			m.lastErr = nil
			m.tokenInput = ""
			m.editingGitlab = m.menuCursor == settingsItemGitlabToken
			m.step = SettingsStepToken
		case settingsItemIdentity:
			if !m.gitLoaded {
				break
			}
			m.lastMsg = ""
			m.lastErr = nil
			m.identityInput = [2]string{m.gitName, m.gitEmail}
			m.identityField = 0
			m.step = SettingsStepIdentity
		case settingsItemSigning, settingsItemKeys:
			m.lastMsg = ""
			m.lastErr = nil
			var cmd tea.Cmd
			m.signing, cmd = newSigningFlow("", "global", m.scopes, m.menuCursor == settingsItemKeys)
			m.step = SettingsStepSigning
			return m, cmd
		case settingsItemFrozen, settingsItemFavorites, settingsItemPresets:
			m.lastMsg = ""
			m.lastErr = nil
			m.listItem = m.menuCursor
			m.entries = settingsEntries(m.cfg, m.listItem)
			m.listCursor = 0
			m.step = SettingsStepList
		}
	}
	return m, nil
}

func (m SettingsModel) handleTokenKey(msg tea.KeyMsg) (SettingsModel, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.tokenInput = ""
		m.step = SettingsStepMenu
	case tea.KeyEnter:
		token := strings.TrimSpace(m.tokenInput)
		m.tokenInput = ""
		if m.editingGitlab {
			m.savedGitlabToken = token
		} else {
			m.savedToken = token
		}
		return m, saveTokenCmd(m.editingGitlab, token)
	default:
		m.tokenInput = editLine(m.tokenInput, msg)
	}
	return m, nil
}

// editLine applies a key to an append-only, single-line input.
func editLine(s string, msg tea.KeyMsg) string {
	switch msg.Type {
	case tea.KeyBackspace:
		if runes := []rune(s); len(runes) > 0 {
			return string(runes[:len(runes)-1])
		}
	case tea.KeyCtrlU:
		return ""
	case tea.KeyRunes, tea.KeySpace:
		return s + string(msg.Runes)
	}
	return s
}

func (m SettingsModel) handleIdentityKey(msg tea.KeyMsg) (SettingsModel, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		if m.identityField == 0 {
			m.step = SettingsStepMenu
		} else {
			m.identityField--
		}
	case tea.KeyEnter, tea.KeyTab:
		if m.identityField == 0 {
			m.identityField++
			break
		}
		m.identityInput[0] = strings.TrimSpace(m.identityInput[0])
		m.identityInput[1] = strings.TrimSpace(m.identityInput[1])
		return m, saveIdentityCmd(m.identityInput[0], m.identityInput[1])
	default:
		m.identityInput[m.identityField] = editLine(m.identityInput[m.identityField], msg)
	}
	return m, nil
}

// updateSigning runs the signing flow and returns to the menu once it is over.
func (m SettingsModel) updateSigning(msg tea.Msg) (SettingsModel, tea.Cmd) {
	var cmd tea.Cmd
	m.signing, cmd = m.signing.Update(msg)
	if m.step == SettingsStepSigning && m.signing.done() {
		m.step = SettingsStepMenu
		m.lastMsg, m.lastErr = m.signing.lastMsg, m.signing.lastErr
		return m, tea.Batch(cmd, loadGitGlobalCmd())
	}
	return m, cmd
}

func (m SettingsModel) handleListKey(msg tea.KeyMsg) (SettingsModel, tea.Cmd) {
	armed := m.confirmRemove
	m.confirmRemove = false
	switch msg.String() {
	case "esc":
		m.lastMsg = ""
		m.lastErr = nil
		m.step = SettingsStepMenu
	case "up", "k":
		if m.listCursor > 0 {
			m.listCursor--
		}
	case "down", "j":
		if m.listCursor < len(m.entries)-1 {
			m.listCursor++
		}
	case "x", "delete":
		if m.listCursor >= len(m.entries) {
			break
		}
		if !armed {
			// NOTE: saved data cannot be recovered once removed.
			m.confirmRemove = true
			m.lastMsg, m.lastErr = "Press x again to remove "+m.entries[m.listCursor].name, nil
			break
		}
		m.lastMsg = ""
		return m, removeSettingsEntryCmd(m.listItem, m.entries[m.listCursor])
	}
	return m, nil
}

func (m SettingsModel) handlePMKey(msg tea.KeyMsg) (SettingsModel, tea.Cmd) {
	choices := m.pmChoices()
	switch msg.String() {
	case "esc":
		m.lastMsg = ""
		m.lastErr = nil
		m.step = SettingsStepMenu
	case "up", "k":
		if m.pmCursor > 0 {
			m.pmCursor--
		}
	case "down", "j":
		if m.pmCursor < len(choices)-1 {
			m.pmCursor++
		}
	case "enter":
		chosen := choices[m.pmCursor]
		m.currentPM = chosen
		return m, savePMCmd(chosen)
	}
	return m, nil
}

func (m SettingsModel) pmChoices() []packagemanager.PM {
	var base []packagemanager.PM
	if m.pmsDetected && len(m.installedPMs) > 0 {
		base = m.installedPMs
	} else {
		base = packagemanager.All()
	}
	return append([]packagemanager.PM{packagemanager.None}, base...)
}

func (m SettingsModel) pmCursorFor(pm packagemanager.PM) int {
	for i, p := range m.pmChoices() {
		if p == pm {
			return i
		}
	}
	return 0
}

func (m SettingsModel) View() string {
	switch m.step {
	case SettingsStepPM:
		return m.viewPM()
	case SettingsStepToken:
		return m.viewToken()
	case SettingsStepIdentity:
		return m.viewIdentity()
	case SettingsStepSigning:
		return "\n" + styles.TitleStyle.Render("  Settings › "+settingsItemNames[m.menuCursor]) + "\n\n" + m.signing.View()
	case SettingsStepList:
		return m.viewList()
	default:
		return m.viewMenu()
	}
}

func (m SettingsModel) viewMenu() string {
	var sb strings.Builder
	sb.WriteString("\n")
	sb.WriteString(styles.TitleStyle.Render("  Settings") + "\n")
	sb.WriteString("\n")

	if m.lastMsg != "" {
		if m.lastErr != nil {
			sb.WriteString(styles.ErrorStyle.Render("  "+m.lastMsg) + "\n\n")
		} else {
			sb.WriteString(styles.SuccessStyle.Render("  "+m.lastMsg) + "\n\n")
		}
	}

	pmLabel := pmDisplayLabel(m.currentPM)
	if !m.pmsDetected {
		pmLabel += "  detecting…"
	}
	tokenLabel := func(tok string) string {
		if tok == "" {
			return "not set"
		}
		return cli.MaskToken(tok)
	}

	gitValue := func(v string) string {
		switch {
		case !m.gitLoaded:
			return "loading…"
		case v == "":
			return "not set"
		}
		return v
	}
	identity := m.gitName
	if m.gitEmail != "" {
		identity = strings.TrimSpace(identity + " <" + m.gitEmail + ">")
	}
	signing := "off (global)"
	if m.gitSigning {
		signing = "on (global)"
	}
	values := [settingsItemCount]string{
		pmLabel, tokenLabel(m.savedToken), tokenLabel(m.savedGitlabToken),
		gitValue(identity), gitValue(signing), "GPG / SSH",
		count(len(settingsEntries(m.cfg, settingsItemFrozen))),
		count(len(settingsEntries(m.cfg, settingsItemFavorites))),
		count(len(m.cfg.Presets)),
	}
	for i, name := range settingsItemNames {
		if title, ok := settingsSections[i]; ok {
			if i > 0 {
				sb.WriteString("\n")
			}
			sb.WriteString(styles.SubtitleStyle.Render("  "+title) + "\n")
		}
		label := fmt.Sprintf("%-18s%s", name, styles.DimStyle.Render(values[i]+" ›"))
		if i == m.menuCursor {
			fmt.Fprintf(&sb, "%s%s\n", styles.CursorStyle.Render("  ❯❯"), styles.SelectedStyle.Render(" "+label))
		} else {
			fmt.Fprintf(&sb, "      %s\n", styles.MutedStyle.Render(label))
		}
		if i == settingsItemToken {
			sb.WriteString(styles.DimStyle.Render("        "+m.scopesLabel()) + "\n")
		}
	}

	sb.WriteString("\n")
	sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [↵] select   [esc] back   [q] quit") + "\n")
	return sb.String()
}

func count(n int) string {
	if n == 0 {
		return "none"
	}
	return fmt.Sprintf("%d", n)
}

// scopesLabel shows the scopes of the GitHub token kapi resolves, which may
// come from GITHUB_TOKEN or gh rather than the saved one.
func (m SettingsModel) scopesLabel() string {
	switch {
	case !m.scopesFetched:
		return "scopes: checking…"
	case m.scopesErr != nil:
		return "scopes: " + m.scopesErr.Error()
	}
	mark := func(name string, ok bool) string {
		if ok {
			return name + " ✓"
		}
		return name + " ✗"
	}
	return "scopes: " + strings.Join([]string{
		mark("repo", m.scopes.Repo),
		mark("write:ssh_signing_key", m.scopes.WriteSSHSigningKey),
		mark("write:gpg_key", m.scopes.WriteGPGKey),
	}, "  ")
}

func (m SettingsModel) viewIdentity() string {
	var sb strings.Builder
	sb.WriteString("\n")
	sb.WriteString(styles.TitleStyle.Render("  Git identity") + "\n")
	sb.WriteString(styles.DimStyle.Render("  Global user.name and user.email, used by every commit on this machine.") + "\n")
	sb.WriteString(styles.DimStyle.Render("  Leave a field empty to unset it.") + "\n\n")
	for i, label := range []string{"Name:  ", "Email: "} {
		value := m.identityInput[i]
		if i == m.identityField {
			value += styles.TitleStyle.Render("_")
		}
		fmt.Fprintf(&sb, "  %s%s\n", styles.MutedStyle.Render(label), value)
	}
	sb.WriteString("\n")
	sb.WriteString(styles.MutedStyle.Render("  [↵] next / save   [ctrl+u] clear   [esc] back") + "\n")
	return sb.String()
}

func (m SettingsModel) viewList() string {
	var sb strings.Builder
	sb.WriteString("\n")
	sb.WriteString(styles.TitleStyle.Render("  Settings › "+settingsItemNames[m.listItem]) + "\n\n")
	if m.lastMsg != "" {
		if m.lastErr != nil {
			sb.WriteString(styles.ErrorStyle.Render("  "+m.lastMsg) + "\n\n")
		} else {
			sb.WriteString(styles.SuccessStyle.Render("  "+m.lastMsg) + "\n\n")
		}
	}
	if len(m.entries) == 0 {
		sb.WriteString(styles.DimStyle.Render("  Nothing saved.") + "\n")
	}
	group := ""
	for i, e := range m.entries {
		if e.group != group {
			group = e.group
			sb.WriteString(styles.SubtitleStyle.Render("  "+group) + "\n")
		}
		line := e.name + "  " + styles.DimStyle.Render(e.detail)
		if i == m.listCursor {
			fmt.Fprintf(&sb, "%s%s\n", styles.CursorStyle.Render("  ❯❯"), styles.SelectedStyle.Render(" "+line))
		} else {
			fmt.Fprintf(&sb, "      %s\n", line)
		}
	}
	sb.WriteString("\n")
	sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [x] remove   [esc] back   [q] quit") + "\n")
	return sb.String()
}

func (m SettingsModel) viewToken() string {
	var sb strings.Builder
	sb.WriteString("\n")
	if m.editingGitlab {
		sb.WriteString(styles.TitleStyle.Render("  GitLab token") + "\n")
		sb.WriteString(styles.DimStyle.Render("  gitlab.com personal access token with the api scope.") + "\n")
	} else {
		sb.WriteString(styles.TitleStyle.Render("  GitHub token") + "\n")
		sb.WriteString(styles.DimStyle.Render("  Classic token with the repo, write:ssh_signing_key and write:gpg_key scopes.") + "\n")
	}
	sb.WriteString(styles.DimStyle.Render("  Leave empty and confirm to remove the saved token.") + "\n")
	switch {
	case m.editingGitlab && m.gitlabTokenFromEnv:
		sb.WriteString(styles.SubtitleStyle.Render("  ⚠ GITLAB_TOKEN is set in your environment and takes precedence.") + "\n")
	case !m.editingGitlab && m.tokenFromEnv:
		sb.WriteString(styles.SubtitleStyle.Render("  ⚠ GITHUB_TOKEN is set in your environment and takes precedence.") + "\n")
	}
	sb.WriteString("\n")

	masked := strings.Repeat("•", len([]rune(m.tokenInput)))
	fmt.Fprintf(&sb, "  %s%s%s\n", styles.MutedStyle.Render("Token: "), masked, styles.TitleStyle.Render("_"))

	sb.WriteString("\n")
	sb.WriteString(styles.MutedStyle.Render("  [↵] save   [ctrl+u] clear   [esc] cancel") + "\n")
	return sb.String()
}

func (m SettingsModel) viewPM() string {
	var sb strings.Builder
	sb.WriteString("\n")
	sb.WriteString(styles.TitleStyle.Render("  Package manager") + "\n")

	choices := m.pmChoices()
	if m.pmsDetected && len(m.installedPMs) > 0 {
		sb.WriteString(styles.DimStyle.Render("  Showing package managers installed on this machine.") + "\n")
	} else if m.pmsDetected {
		sb.WriteString(styles.DimStyle.Render("  No package manager detected — showing all options.") + "\n")
	} else {
		sb.WriteString(styles.DimStyle.Render("  Detecting…") + "\n")
	}
	sb.WriteString("\n")

	for i, pm := range choices {
		isSelected := pm == m.currentPM
		isCursor := i == m.pmCursor

		lbl := pmDisplayLabel(pm)
		if isSelected {
			lbl += styles.SuccessStyle.Render("  ✓ current")
		}

		var line string
		if isCursor {
			cur := styles.CursorStyle.Render("  ❯❯")
			line = fmt.Sprintf("%s%s\n", cur, styles.SelectedStyle.Render(" "+lbl))
		} else {
			line = fmt.Sprintf("      %s\n", styles.DimStyle.Render(lbl))
		}
		sb.WriteString(line)
	}

	sb.WriteString("\n")
	sb.WriteString(styles.MutedStyle.Render("  [↑↓] navigate   [↵] select   [esc] back   [q] quit") + "\n")
	return sb.String()
}

func pmDisplayLabel(pm packagemanager.PM) string {
	if pm == packagemanager.None {
		return "No preference"
	}
	return pm.Label()
}
