package screens

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/ecosystem"
	"github.com/slouowzee/kapi/internal/registry"
	"github.com/slouowzee/kapi/internal/trends"
	"github.com/slouowzee/kapi/tui/styles"
)

type frameworksLoadedMsg struct {
	frameworks []registry.Framework
	err        error
}

type releasesLoadedMsg struct {
	product  string
	releases []trends.Release
	err      error
}

func loadReleasesCmd(product string) tea.Cmd {
	return func() tea.Msg {
		rs, err := trends.Releases(context.Background(), product)
		return releasesLoadedMsg{product: product, releases: rs, err: err}
	}
}

type trendsLoadedMsg struct {
	frameworkID string
	stats       trends.Stats
}

func loadFrameworksCmd() tea.Cmd {
	return func() tea.Msg {
		fw, err := registry.Load()
		return frameworksLoadedMsg{frameworks: fw, err: err}
	}
}

func loadTrendsCmd(fw registry.Framework) tea.Cmd {
	return func() tea.Msg {
		stats := trends.Fetch(context.Background(), fw.NpmPackage, fw.PackagistPackage, fw.GithubRepo, config.GithubToken())
		return trendsLoadedMsg{frameworkID: fw.ID, stats: stats}
	}
}

type FrameworkModel struct {
	width  int
	height int

	ecosystem string
	targetDir string

	all     []registry.Framework
	visible []registry.Framework
	// variants holds every framework of the ecosystem, variants included;
	// all and visible only list the parents. variantIdx is the variant picked
	// for each parent ID (0, the parent itself, when unset).
	variants   []registry.Framework
	variantIdx map[string]int

	query  string
	cursor int

	loading bool
	loadErr error

	// statsCache holds loaded trends; statsPending marks a framework whose
	// trends were already requested so cursor movement does not refetch it.
	statsCache   map[string]trends.Stats
	statsPending map[string]bool

	selected registry.Framework
	done     bool

	// configuring is the version and options step of the picked framework
	// (pending); picked marks the options toggled on. releases are the
	// maintained cycles, releaseIdx the picked one (0, the latest).
	configuring bool
	pending     registry.Framework
	optCursor   int
	picked      map[string]bool
	releases    []trends.Release
	releaseIdx  int
	releasesErr error

	backPressed bool
}

func NewFramework(width, height int, eco ecosystem.Ecosystem, targetDir string) FrameworkModel {
	ecoStr := "php"
	if eco == ecosystem.ECOSYSTEM_JS {
		ecoStr = "js"
	}
	return FrameworkModel{
		width:        width,
		height:       height,
		ecosystem:    ecoStr,
		targetDir:    targetDir,
		loading:      true,
		statsCache:   make(map[string]trends.Stats),
		statsPending: make(map[string]bool),
	}
}

func (m *FrameworkModel) SetSize(width, height int) {
	m.width = width
	m.height = height
}

func (m FrameworkModel) SelectedFramework() registry.Framework { return m.selected }
func (m FrameworkModel) Done() bool                            { return m.done }
func (m FrameworkModel) IsBack() bool                          { return m.backPressed }

func (m *FrameworkModel) ConsumeBack() { m.backPressed = false }
func (m *FrameworkModel) ConsumeDone() { m.done = false }

func (m FrameworkModel) Init() tea.Cmd {
	return loadFrameworksCmd()
}

// currentFramework is the focused framework, resolved to its picked variant.
func (m FrameworkModel) currentFramework() (registry.Framework, bool) {
	if len(m.visible) == 0 || m.cursor >= len(m.visible) {
		return registry.Framework{}, false
	}
	fw := m.visible[m.cursor]
	if vs := registry.Variants(m.variants, fw.ID); len(vs) > 0 {
		return vs[m.variantIdx[fw.ID]], true
	}
	return fw, true
}

// cycleVariant moves the focused framework's variant by delta, wrapping.
func (m *FrameworkModel) cycleVariant(delta int) {
	if len(m.visible) == 0 || m.cursor >= len(m.visible) {
		return
	}
	id := m.visible[m.cursor].ID
	vs := registry.Variants(m.variants, id)
	if len(vs) == 0 {
		return
	}
	if m.variantIdx == nil {
		m.variantIdx = make(map[string]int)
	}
	m.variantIdx[id] = (m.variantIdx[id] + delta + len(vs)) % len(vs)
}

// applyFilter refilters the list; a framework also matches through one of
// its variants, which then becomes the picked one ("api" finds Symfony with
// API Platform).
func (m *FrameworkModel) applyFilter() {
	m.cursor = 0
	if m.query == "" {
		m.visible = m.all
		return
	}
	m.visible = nil
	for _, fw := range m.all {
		if len(fuzzyFilter([]registry.Framework{fw}, m.query)) > 0 {
			m.visible = append(m.visible, fw)
			continue
		}
		for i, v := range registry.Variants(m.variants, fw.ID) {
			v.Name = v.Variant
			if len(fuzzyFilter([]registry.Framework{v}, m.query)) > 0 {
				if m.variantIdx == nil {
					m.variantIdx = make(map[string]int)
				}
				m.variantIdx[fw.ID] = i
				m.visible = append(m.visible, fw)
				break
			}
		}
	}
}

func (m FrameworkModel) Update(msg tea.Msg) (FrameworkModel, tea.Cmd) {
	m, cmd := m.update(msg)
	if trendsCmd := m.requestFocusedTrends(); trendsCmd != nil {
		return m, tea.Batch(cmd, trendsCmd)
	}
	return m, cmd
}

// requestFocusedTrends fetches trends for the framework under the cursor,
// once: eagerly fetching every framework in the list would mean downloading
// packagist/npm stats and a GitHub stars call for all of them on every visit,
// which alone can exhaust the unauthenticated GitHub rate limit.
func (m *FrameworkModel) requestFocusedTrends() tea.Cmd {
	fw, ok := m.currentFramework()
	if !ok {
		return nil
	}
	if _, cached := m.statsCache[fw.ID]; cached {
		return nil
	}
	if m.statsPending[fw.ID] {
		return nil
	}
	if m.statsPending == nil {
		m.statsPending = make(map[string]bool)
	}
	m.statsPending[fw.ID] = true
	return loadTrendsCmd(fw)
}

func (m FrameworkModel) update(msg tea.Msg) (FrameworkModel, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case frameworksLoadedMsg:
		m.loading = false
		if msg.err != nil {
			m.loadErr = msg.err
			break
		}
		for _, fw := range msg.frameworks {
			if fw.Ecosystem != m.ecosystem {
				continue
			}
			m.variants = append(m.variants, fw)
			if fw.VariantOf == "" {
				m.all = append(m.all, fw)
			}
		}
		m.visible = m.all
		m.cursor = 0

	case releasesLoadedMsg:
		if m.configuring && msg.product == m.pending.EOLProduct {
			m.releases, m.releasesErr = msg.releases, msg.err
		}

	case trendsLoadedMsg:
		if m.statsCache == nil {
			m.statsCache = make(map[string]trends.Stats)
		}
		m.statsCache[msg.frameworkID] = msg.stats

	case tea.KeyMsg:
		if m.loading {
			if msg.String() == "esc" {
				m.backPressed = true
			}
			break
		}
		if m.configuring {
			m.updateOptions(msg)
			break
		}
		switch msg.String() {
		case "esc":
			if m.query != "" {
				m.query = ""
				m.applyFilter()
			} else {
				m.backPressed = true
			}
		case "enter":
			if fw, ok := m.currentFramework(); ok {
				if len(fw.Options) > 0 || fw.EOLProduct != "" {
					m.configuring, m.pending, m.optCursor, m.picked = true, fw, 0, map[string]bool{}
					m.releases, m.releaseIdx, m.releasesErr = nil, 0, nil
					if fw.EOLProduct != "" {
						return m, loadReleasesCmd(fw.EOLProduct)
					}
					break
				}
				m.selected = fw
				m.done = true
			}
		case "left":
			m.cycleVariant(-1)
		case "right":
			m.cycleVariant(1)
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.visible)-1 {
				m.cursor++
			}
		case "backspace":
			if len(m.query) > 0 {
				runes := []rune(m.query)
				m.query = string(runes[:len(runes)-1])
				m.applyFilter()
			}
		default:
			if len(msg.Runes) > 0 {
				m.query += string(msg.Runes)
				m.applyFilter()
			}
		}
	}

	return m, nil
}

func (m *FrameworkModel) updateOptions(msg tea.KeyMsg) {
	opts := m.pending.Options
	switch msg.String() {
	case "esc":
		m.configuring = false
	case "up", "k":
		if m.optCursor > 0 {
			m.optCursor--
		}
	case "down", "j":
		if m.optCursor < len(opts)-1 {
			m.optCursor++
		}
	case "left", "right":
		if n := len(m.releases); n > 0 {
			delta := 1
			if msg.String() == "left" {
				delta = -1
			}
			m.releaseIdx = (m.releaseIdx + delta + n) % n
		}
	case " ":
		if len(opts) > 0 {
			id := opts[m.optCursor].ID
			m.picked[id] = !m.picked[id]
		}
	case "enter":
		fw := m.pending
		fw.Version = ""
		// NOTE: the first cycle is the latest one: leaving the version empty
		// keeps the initializer's own latest instead of pinning it.
		if m.releaseIdx > 0 && m.releaseIdx < len(m.releases) {
			fw.Version = m.releases[m.releaseIdx].Cycle
		}
		fw.Chosen = nil
		for _, o := range opts {
			if m.picked[o.ID] {
				fw.Chosen = append(fw.Chosen, o.ID)
			}
		}
		m.selected, m.done, m.configuring = fw, true, false
	}
}

func (m FrameworkModel) renderOptions() string {
	var sb strings.Builder
	if m.pending.EOLProduct != "" {
		sb.WriteString(styles.MutedStyle.Render(" Version  ") + m.releaseLabel() + "\n\n")
	}
	if len(m.pending.Options) == 0 {
		return sb.String()
	}
	sb.WriteString(styles.MutedStyle.Render(" Options passed to the initializer") + "\n\n")
	for i, o := range m.pending.Options {
		box := "[ ]"
		if m.picked[o.ID] {
			box = "[x]"
		}
		line := " " + box + " " + o.Label
		args := styles.DimStyle.Render("  " + strings.Join(o.Args, " "))
		if i == m.optCursor {
			fmt.Fprintf(&sb, "%s%s%s\n", styles.CursorStyle.Render(" ❯❯"), styles.SelectedStyle.Render(line), args)
		} else {
			fmt.Fprintf(&sb, "    %s%s\n", styles.DimStyle.Render(line), args)
		}
	}
	sb.WriteString("\n" + styles.DimStyle.Render(" Unchecked options are left to the initializer's own questions.") + "\n")
	return sb.String()
}

func (m FrameworkModel) releaseLabel() string {
	switch {
	case m.releasesErr != nil:
		return styles.DimStyle.Render("latest (release list unavailable)")
	case m.releases == nil:
		return styles.DimStyle.Render("loading…")
	case len(m.releases) == 0:
		return styles.DimStyle.Render("latest")
	}
	r := m.releases[m.releaseIdx]
	name := r.Cycle
	if m.releaseIdx == 0 {
		name = "latest (" + r.Cycle + ")"
	}
	details := []string{}
	if r.LTS {
		details = append(details, "LTS")
	}
	if r.EOL != "" {
		details = append(details, "supported until "+r.EOL)
	}
	return styles.SelectedStyle.Render("‹ "+name+" ›") +
		styles.DimStyle.Render("  "+strings.Join(details, " · "))
}

func layoutWidths(totalWidth int) (listWidth, panelWidth int) {
	const margin = 6
	avail := totalWidth - margin
	listWidth = (avail * 6) / 10
	if listWidth < 30 {
		listWidth = 30
	}
	panelWidth = avail - listWidth - 3
	if panelWidth < 20 {
		panelWidth = 20
	}
	return
}

func (m FrameworkModel) View() string {
	var sb strings.Builder

	sb.WriteString("\n")
	sb.WriteString(styles.TitleStyle.Render("  Which framework?") + "\n")
	sb.WriteString(styles.DimStyle.Render("  "+truncatePath(m.targetDir)) + "\n")
	sb.WriteString("\n")

	if m.loading {
		sb.WriteString(styles.DimStyle.Render("  Loading…") + "\n")
		sb.WriteString("\n")
		sb.WriteString(styles.MutedStyle.Render("  [esc] back   [ctrl+c] quit") + "\n")
		return sb.String()
	}

	if m.loadErr != nil {
		sb.WriteString(styles.ErrorStyle.Render("  ✗ Failed to load frameworks: "+m.loadErr.Error()) + "\n")
		sb.WriteString("\n")
		sb.WriteString(styles.MutedStyle.Render("  [esc] back   [ctrl+c] quit") + "\n")
		return sb.String()
	}

	listWidth, panelWidth := layoutWidths(m.width)
	boxHeight := 13

	leftCol := m.renderList(listWidth)
	if m.configuring {
		leftCol = m.renderOptions()
	}
	rightCol := m.renderStats()

	leftStyle := lipgloss.NewStyle().
		Width(listWidth).
		Height(boxHeight).
		PaddingRight(2).
		Border(lipgloss.NormalBorder(), false, true, false, false).
		BorderForeground(styles.COLOR_MUTED)

	rightStyle := lipgloss.NewStyle().
		Width(panelWidth).
		Height(boxHeight).
		PaddingLeft(2)

	row := lipgloss.JoinHorizontal(lipgloss.Top,
		leftStyle.Render(leftCol),
		rightStyle.Render(rightCol),
	)

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(styles.COLOR_MUTED).
		MarginLeft(2).
		Padding(0, 1).
		Render(row)

	sb.WriteString(box + "\n\n")

	if m.configuring {
		hints := "  "
		if len(m.pending.Options) > 0 {
			hints += "[↑↓] navigate   [space] toggle   "
		}
		if len(m.releases) > 1 {
			hints += "[←→] version   "
		}
		sb.WriteString(styles.MutedStyle.Render(hints+"[↵] continue   [esc] back   [ctrl+c] quit") + "\n")
		return sb.String()
	}
	hints := "  [↑↓] navigate   "
	if fw, ok := m.currentFramework(); ok && fw.Variant != "" {
		hints += "[←→] variant   "
	}
	if m.query != "" {
		hints += "[↵] select   [esc] clear   [ctrl+c] quit"
	} else {
		hints += "[↵] select   [esc] back   [ctrl+c] quit"
	}
	sb.WriteString(styles.MutedStyle.Render(hints) + "\n")

	return sb.String()
}

func (m FrameworkModel) renderList(listWidth int) string {
	var sb strings.Builder

	sepWidth := listWidth

	if m.query == "" {
		sb.WriteString(styles.MutedStyle.Render(" Search: ") +
			styles.DimStyle.Render("type to filter…") +
			styles.TitleStyle.Render("_") + "\n")
	} else {
		sb.WriteString(styles.MutedStyle.Render(" Search: ") +
			m.query +
			styles.TitleStyle.Render("_") + "\n")
	}

	if sepWidth > 2 {
		sepWidth -= 2
	}
	separator := styles.DimStyle.Render(strings.Repeat("─", sepWidth))

	if len(m.visible) == 0 {
		sb.WriteString(separator + "\n")
		sb.WriteString(styles.DimStyle.Render(" No match") + "\n")
		return sb.String()
	}

	sb.WriteString(separator + "\n")

	const VISIBLE = 9
	total := len(m.visible)

	windowStart, windowEnd := scrollWindow(m.cursor, total, VISIBLE)

	if windowStart > 0 {
		sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("    ↑ %d more", windowStart)) + "\n")
	}

	for i, fw := range m.visible[windowStart:windowEnd] {
		absIdx := windowStart + i
		variant := ""
		if vs := registry.Variants(m.variants, fw.ID); len(vs) > 0 {
			variant = styles.MutedStyle.Render("  ‹" + vs[m.variantIdx[fw.ID]].Variant + "›")
		}
		if absIdx == m.cursor {
			cur := styles.CursorStyle.Render(" ❯❯")
			label := styles.SelectedStyle.Render(" " + fw.Name)
			fmt.Fprintf(&sb, "%s%s%s\n", cur, label, variant)
		} else {
			fmt.Fprintf(&sb, "    %s%s\n", styles.DimStyle.Render(fw.Name), variant)
		}
	}

	if windowEnd < total {
		sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("    ↓ %d more", total-windowEnd)) + "\n")
	}

	return sb.String()
}

func (m FrameworkModel) renderStats() string {
	fw, ok := m.currentFramework()
	if !ok {
		return styles.DimStyle.Render("No framework selected")
	}

	var sb strings.Builder

	sb.WriteString(styles.TitleStyle.Render(fw.Name) + "\n")
	if fw.Variant != "" {
		parent := fw.ID
		if fw.VariantOf != "" {
			parent = fw.VariantOf
		}
		n := len(registry.Variants(m.variants, parent))
		sb.WriteString(styles.MutedStyle.Render("Variant  ") +
			styles.SelectedStyle.Render("‹ "+fw.Variant+" ›") +
			styles.DimStyle.Render(fmt.Sprintf("  %d/%d", m.variantIdx[parent]+1, n)) + "\n")
	}
	sb.WriteString(styles.DimStyle.Render(fw.Description) + "\n")

	if len(fw.Tags) > 0 {
		tags := strings.Join(fw.Tags, "  ")
		sb.WriteString("\n" + styles.DimStyle.Render(tags) + "\n")
	}

	sb.WriteString("\n")

	stats, cached := m.statsCache[fw.ID]
	if !cached {
		sb.WriteString(styles.DimStyle.Render("Loading stats…") + "\n")
		return sb.String()
	}

	if stats.Err != nil && stats.Stars == 0 && stats.WeeklyDownloads == 0 {
		sb.WriteString(styles.DimStyle.Render("Stats unavailable") + "\n")
		return sb.String()
	}

	if stats.LatestVersion != "" {
		sb.WriteString(styles.MutedStyle.Render("Version  ") +
			styles.SelectedStyle.Render(stats.LatestVersion) + "\n")
	}
	if stats.Stars > 0 {
		sb.WriteString(styles.MutedStyle.Render("Stars    ") +
			styles.SubtitleStyle.Render(formatNum(stats.Stars)) + "\n")
	}
	if stats.WeeklyDownloads > 0 {
		label := "Weekly   "
		if fw.PackagistPackage != "" {
			label = "Total    "
		}
		sb.WriteString(styles.MutedStyle.Render(label) +
			styles.MutedStyle.Render(formatNum(stats.WeeklyDownloads)) + "\n")
	}
	if fw.GithubRepo != "" {
		sb.WriteString("\n" + styles.LinkStyle.Render("github.com/"+fw.GithubRepo) + "\n")
	}

	return sb.String()
}

func formatNum(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func fuzzyFilter(frameworks []registry.Framework, query string) []registry.Framework {
	if query == "" {
		return frameworks
	}
	q := strings.ToLower(query)
	var results []registry.Framework
	for _, fw := range frameworks {
		name := strings.ToLower(fw.Name)
		if strings.Contains(name, q) {
			results = append(results, fw)
			continue
		}
		matched := false
		for _, tag := range fw.Tags {
			if strings.Contains(strings.ToLower(tag), q) {
				matched = true
				break
			}
		}
		if matched {
			results = append(results, fw)
			continue
		}
		if levenshtein(q, name) <= 2 {
			results = append(results, fw)
		}
	}
	return results
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	row := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		row[j] = j
	}

	for i := 1; i <= la; i++ {
		prevDiag := row[0]
		row[0] = i
		for j := 1; j <= lb; j++ {
			prevDiagTemp := row[j]
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			row[j] = min(row[j-1]+1, row[j]+1, prevDiag+cost)
			prevDiag = prevDiagTemp
		}
	}
	return row[lb]
}
