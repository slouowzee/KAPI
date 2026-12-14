package screens

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/packages"
	"github.com/slouowzee/kapi/internal/registry"
	"github.com/slouowzee/kapi/internal/trends"
	"github.com/slouowzee/kapi/tui/styles"
)

const (
	PACKAGES_DEBOUNCE = 300 * time.Millisecond
)

type favoritesLoadedMsg struct {
	favorites []packages.Package
}

func loadFavoritesCmd(frameworkID string) tea.Cmd {
	return func() tea.Msg {
		cfg, err := config.Load()
		if err != nil {
			return favoritesLoadedMsg{}
		}
		var favs []packages.Package
		for _, f := range cfg.Favorites[frameworkID] {
			favs = append(favs, packages.Package{
				Name:        f.Name,
				Description: f.Description,
			})
		}
		return favoritesLoadedMsg{favorites: favs}
	}
}

type defaultsLoadedMsg struct {
	results []packages.Package
}

func loadDefaultsCmd(fw registry.Framework, isPhp bool) tea.Cmd {
	return func() tea.Msg {
		names, ok := packages.DefaultsByFramework[fw.ID]
		if !ok {
			// NOTE: a variant without its own list shares its framework's.
			names = packages.DefaultsByFramework[fw.VariantOf]
		}
		if len(names) == 0 {
			return defaultsLoadedMsg{}
		}
		return defaultsLoadedMsg{results: packages.FetchDefaults(context.Background(), names, isPhp)}
	}
}

type coreVersionsMsg struct {
	versions map[string]string
}

// loadCoreVersionsCmd resolves the version the project gets of the packages
// identifying its framework (laravel/framework → the latest 12.x), from the
// release cycles picked on the Framework screen.
func loadCoreVersionsCmd(fw registry.Framework) tea.Cmd {
	return func() tea.Msg {
		releases, err := trends.Releases(context.Background(), fw.EOLProduct)
		if err != nil || len(releases) == 0 {
			return coreVersionsMsg{}
		}
		version := releases[0].Latest
		for _, r := range releases {
			if r.Cycle == fw.Version {
				version = r.Latest
			}
		}
		// NOTE: a variant is identified by its framework's own package
		// (API Platform's cycle is Symfony's, not api-platform/core's).
		root := fw
		if all, err := registry.Load(); err == nil && fw.VariantOf != "" {
			for _, f := range all {
				if f.ID == fw.VariantOf {
					root = f
				}
			}
		}
		if len(root.Detect) == 0 {
			return coreVersionsMsg{}
		}
		versions := map[string]string{}
		for _, name := range strings.Split(root.Detect[0], "|") {
			versions[name] = version
			for _, related := range coreFamilies[name] {
				versions[related] = version
			}
		}
		return coreVersionsMsg{versions: versions}
	}
}

// coreFamilies are the packages released in lockstep with a framework
// package: libraries usually require those rather than the framework itself
// (Filament requires illuminate/support). "illuminate/" covers the vendor;
// Symfony is listed by name, its vendor also ships independently versioned
// packages (polyfills, contracts, Flex).
var coreFamilies = map[string][]string{
	"laravel/framework":        {"illuminate/"},
	"symfony/framework-bundle": {"symfony/http-kernel", "symfony/dependency-injection", "symfony/config", "symfony/http-foundation", "symfony/console"},
}

type compatMsg struct {
	name   string
	compat packages.Compat
	err    error
}

func checkCompatCmd(name string, isPhp bool, core map[string]string) tea.Cmd {
	return func() tea.Msg {
		c, err := packages.CheckCompat(context.Background(), name, isPhp, core)
		return compatMsg{name: name, compat: c, err: err}
	}
}

type searchResultMsg struct {
	query   string
	results []packages.Package
	err     error
}

type debounceMsg struct {
	query string
}

type freezeActionMsg struct {
	action     string // "frozen" or "unfrozen"
	name       string
	err        error
	freezeData map[string]config.FreezeVersionPackage
}

func searchCmd(ctx context.Context, query string, isPhp bool) tea.Cmd {
	return func() tea.Msg {
		var results []packages.Package
		var err error
		if isPhp {
			results, err = packages.SearchPackagist(ctx, query)
		} else {
			results, err = packages.SearchNpm(ctx, query)
		}
		return searchResultMsg{query: query, results: results, err: err}
	}
}

type starsLoadedMsg struct {
	repo  string
	stars int64
}

func loadStarsCmd(repo string) tea.Cmd {
	return func() tea.Msg {
		return starsLoadedMsg{repo: repo, stars: packages.Stars(context.Background(), repo)}
	}
}

type versionsLoadedMsg struct {
	name     string
	versions []string
	err      error
}

func loadVersionsCmd(name string, isPhp bool) tea.Cmd {
	return func() tea.Msg {
		versions, err := packages.FetchVersions(context.Background(), name, isPhp)
		return versionsLoadedMsg{name: name, versions: versions, err: err}
	}
}

func debounceCmd(query string) tea.Cmd {
	return tea.Tick(PACKAGES_DEBOUNCE, func(time.Time) tea.Msg {
		return debounceMsg{query: query}
	})
}

func freezeRegistry(isPhp bool) string {
	if isPhp {
		return "packagist"
	}
	return "npm"
}

func freezeTuiCmd(name, version, note string, isPhp bool) tea.Cmd {
	return func() tea.Msg {
		err := config.Update(func(cfg *config.Config) error {
			cfg.SetFrozen(freezeRegistry(isPhp), config.FreezeVersionPackage{Name: name, Version: version, Note: note})
			return nil
		})
		if err != nil {
			return freezeActionMsg{action: "frozen", name: name, err: err}
		}
		return freezeActionMsg{action: "frozen", name: name, freezeData: loadFreezeData(isPhp)}
	}
}

func unfreezeTuiCmd(name string, isPhp bool) tea.Cmd {
	return func() tea.Msg {
		err := config.Update(func(cfg *config.Config) error {
			if !cfg.RemoveFrozen(freezeRegistry(isPhp), name) {
				return fmt.Errorf("%s is not frozen", name)
			}
			return nil
		})
		if err != nil {
			return freezeActionMsg{action: "unfrozen", name: name, err: err}
		}
		return freezeActionMsg{action: "unfrozen", name: name, freezeData: loadFreezeData(isPhp)}
	}
}

type PackagesModel struct {
	width  int
	height int

	framework registry.Framework
	isPhp     bool
	targetDir string

	query           string
	queryPos        int
	results         []packages.Package
	defaults        []packages.Package
	cart            []packages.Package
	favorites       []packages.Package
	cursor          int
	searching       bool
	loadingDefaults bool
	searchErr       error
	initialPrompt   bool

	inCartMode      bool
	inFavoritesMode bool
	cartCursor      int
	favoritesCursor int

	done          bool
	backPressed   bool
	backCancelled bool

	// stars caches GitHub stars by repository; they are fetched only for the
	// package being looked at to stay within GitHub rate limits.
	stars        map[string]int64
	searchCancel context.CancelFunc
	// versionsFor is the package whose versions are being fetched for a freeze.
	versionsFor string
	// confirmLabel describes what enter does ("confirm" in the wizard,
	// "install" when browsing an existing project).
	confirmLabel string

	savedCart    []packages.Package
	freezeData   map[string]config.FreezeVersionPackage
	freezeStatus string

	// Freeze view
	inFreezeView     bool
	freezeViewCursor int

	// Version selection
	selectVersion    bool
	versionCursor    int
	versionList      []string
	freezeTargetName string

	// Note input
	inputNote  bool
	noteBuffer string

	// installed lists the project's dependencies when browsing an existing
	// project (nil in the wizard): the cart then is the wanted state, and
	// confirming applies the difference.
	installed []registry.Dependency
	// versionPicks holds the version chosen for installed packages.
	versionPicks map[string]string
	// pickingInstalled makes the version picker change an installed package
	// instead of freezing it.
	pickingInstalled bool
	confirmDiff      bool
	// confirmApply focuses "apply"; removals are destructive, so cancel is the default.
	confirmApply bool
	// noCompat turns the compatibility check off (browsing an existing
	// project, whose framework version is not the latest one known).
	// coreVersions are the framework packages and the versions the project
	// gets; compat holds the result per cart package, compatPending the
	// checks in flight.
	noCompat      bool
	coreVersions  map[string]string
	compat        map[string]packages.Compat
	compatPending map[string]bool
}

func (m PackagesModel) compatMark(name string) string {
	if m.compatWarning(name) == "" {
		return ""
	}
	return styles.SubtitleStyle.Render(" ⚠")
}

// WithoutCompatCheck disables the framework compatibility warnings.
func (m PackagesModel) WithoutCompatCheck() PackagesModel {
	m.noCompat = true
	return m
}

// requestCartCompat checks the cart packages not checked yet, once the core
// versions are known.
func (m *PackagesModel) requestCartCompat() tea.Cmd {
	if m.noCompat || len(m.coreVersions) == 0 {
		return nil
	}
	if m.compatPending == nil {
		m.compatPending = map[string]bool{}
	}
	var cmds []tea.Cmd
	for _, p := range m.cart {
		if m.compatPending[p.Name] {
			continue
		}
		m.compatPending[p.Name] = true
		cmds = append(cmds, checkCompatCmd(p.Name, m.isPhp, m.coreVersions))
	}
	return tea.Batch(cmds...)
}

// compatWarning describes why the focused package may not install, "" when
// it is compatible or unchecked.
func (m PackagesModel) compatWarning(name string) string {
	c, ok := m.compat[name]
	if !ok || c.OK {
		return ""
	}
	msg := "⚠ latest needs " + c.Core + " " + c.Constraint
	if c.Suggest != "" {
		return msg + ", " + c.Suggest + " fits"
	}
	return msg + ", no release fits"
}

func NewPackages(width, height int, framework registry.Framework, targetDir string) PackagesModel {
	isPhp := framework.Ecosystem == "php"
	freezeData := loadFreezeData(isPhp)
	return PackagesModel{
		width:           width,
		height:          height,
		framework:       framework,
		isPhp:           isPhp,
		targetDir:       targetDir,
		initialPrompt:   true,
		loadingDefaults: true,
		favorites:       []packages.Package{},
		freezeData:      freezeData,
	}
}

func NewPackagesFromCart(width, height int, framework registry.Framework, targetDir string, cart []packages.Package) PackagesModel {
	isPhp := framework.Ecosystem == "php"
	saved := make([]packages.Package, len(cart))
	copy(saved, cart)
	freezeData := loadFreezeData(isPhp)
	return PackagesModel{
		width:           width,
		height:          height,
		framework:       framework,
		isPhp:           isPhp,
		targetDir:       targetDir,
		initialPrompt:   true,
		loadingDefaults: true,
		favorites:       []packages.Package{},
		cart:            append([]packages.Package{}, cart...),
		savedCart:       saved,
		freezeData:      freezeData,
	}
}

// loadFreezeData returns the frozen packages of the registry matching the
// project: npm versions must never be pinned on a composer project and vice versa.
func loadFreezeData(isPhp bool) map[string]config.FreezeVersionPackage {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	freezeData := make(map[string]config.FreezeVersionPackage)
	for _, p := range cfg.FreezeVersionPackages[freezeRegistry(isPhp)] {
		freezeData[p.Name] = p
	}
	return freezeData
}

func (m *PackagesModel) SetSize(width, height int) {
	m.width = width
	m.height = height
}

// WithStatus shows a message under the key hints.
func (m PackagesModel) WithStatus(status string) PackagesModel {
	m.freezeStatus = status
	return m
}

// WithConfirmLabel changes the action shown for the enter key.
func (m PackagesModel) WithConfirmLabel(label string) PackagesModel {
	m.confirmLabel = label
	return m
}

// WithInstalled shows the project's dependencies as checked; unchecking one
// removes it and picking another version changes it.
func (m PackagesModel) WithInstalled(deps []registry.Dependency) PackagesModel {
	// NOTE: non-nil even without dependencies: it marks browse mode.
	m.installed = append([]registry.Dependency{}, deps...)
	m.versionPicks = make(map[string]string)
	m.cart = nil
	for _, d := range deps {
		m.cart = append(m.cart, packages.Package{Name: d.Name, Dev: d.Dev})
	}
	return m
}

func (m PackagesModel) installedDep(name string) (registry.Dependency, bool) {
	for _, d := range m.installed {
		if d.Name == name {
			return d, true
		}
	}
	return registry.Dependency{}, false
}

// isLocked reports whether name is an installed package identifying the
// project's framework, which cannot be removed.
func (m PackagesModel) isLocked(name string) bool {
	_, ok := m.installedDep(name)
	return ok && m.framework.Identifies(name)
}

// installedSuffix renders the installed version, chosen version and lock
// marker shown next to an installed package.
func (m PackagesModel) installedSuffix(name string) string {
	d, ok := m.installedDep(name)
	if !ok {
		return ""
	}
	out := " " + styles.MutedStyle.Render(installedVersion(d))
	if v := m.versionPicks[name]; v != "" {
		out += styles.SubtitleStyle.Render(" → " + v)
	}
	if m.isLocked(name) {
		out += styles.MutedStyle.Render(" 🔒")
	}
	return out
}

func installedVersion(d registry.Dependency) string {
	if d.Version != "" {
		return d.Version
	}
	return d.Constraint
}

// BrowseChanges returns what confirming changes in the project: packages to
// install (new ones and version changes) and installed packages to remove.
// Outside browse mode, the whole cart is installed.
func (m PackagesModel) BrowseChanges() (install, remove []packages.Package) {
	for _, p := range m.cart {
		d, ok := m.installedDep(p.Name)
		if !ok {
			install = append(install, p)
		} else if v := m.versionPicks[p.Name]; v != "" {
			install = append(install, packages.Package{Name: p.Name, PinnedVersion: v, Dev: d.Dev})
		}
	}
	for _, d := range m.installed {
		if !m.isInCart(d.Name) {
			remove = append(remove, packages.Package{Name: d.Name, Dev: d.Dev})
		}
	}
	return install, remove
}

func (m PackagesModel) diffLines() []string {
	install, remove := m.BrowseChanges()
	var lines []string
	for _, p := range remove {
		lines = append(lines, styles.ErrorStyle.Render("- "+p.Name))
	}
	for _, p := range install {
		if d, ok := m.installedDep(p.Name); ok {
			lines = append(lines, styles.SubtitleStyle.Render("↑ "+p.Name+" "+installedVersion(d)+" → "+p.PinnedVersion))
			continue
		}
		label := p.Name
		if v := cmp.Or(p.PinnedVersion, p.LatestVersion); v != "" {
			label += "@" + v
		}
		lines = append(lines, styles.SuccessStyle.Render("+ "+label))
	}
	return lines
}

func (m PackagesModel) confirmHint() string {
	if m.confirmLabel == "" {
		return "[↵] confirm"
	}
	return "[↵] " + m.confirmLabel
}

func (m PackagesModel) SelectedPackages() []packages.Package { return m.cart }
func (m PackagesModel) SavedPackages() []packages.Package    { return m.savedCart }
func (m PackagesModel) Done() bool                           { return m.done }
func (m PackagesModel) IsBack() bool                         { return m.backPressed }
func (m PackagesModel) IsBackCancelled() bool                { return m.backCancelled }

func (m *PackagesModel) ConsumeBack()          { m.backPressed = false }
func (m *PackagesModel) ConsumeBackCancelled() { m.backCancelled = false }
func (m *PackagesModel) ConsumeDone()          { m.done = false }

func (m PackagesModel) getFilteredFavorites() []packages.Package {
	if m.query == "" {
		return m.favorites
	}
	var filtered []packages.Package
	q := strings.ToLower(m.query)
	for _, p := range m.favorites {
		if strings.Contains(strings.ToLower(p.Name), q) || strings.Contains(strings.ToLower(p.Description), q) {
			filtered = append(filtered, p)
		}
	}
	return filtered
}

func (m PackagesModel) getFilteredFrozen() []frozenViewEntry {
	entries := m.frozenPackagesList()
	if m.query == "" {
		return entries
	}
	var filtered []frozenViewEntry
	q := strings.ToLower(m.query)
	for _, e := range entries {
		if strings.Contains(strings.ToLower(e.Name), q) || strings.Contains(strings.ToLower(e.Description), q) {
			filtered = append(filtered, e)
		}
	}
	return filtered
}

func (m PackagesModel) Init() tea.Cmd {
	cmds := []tea.Cmd{loadDefaultsCmd(m.framework, m.isPhp), loadFavoritesCmd(m.framework.ID)}
	if !m.noCompat && m.framework.EOLProduct != "" {
		cmds = append(cmds, loadCoreVersionsCmd(m.framework))
	}
	return tea.Batch(cmds...)
}

// packageDescription returns the description to show in the detail panel,
// or an explanatory placeholder when it is empty. Some packages (e.g. Drupal
// contrib modules and WordPress plugins from wpackagist) are not indexed by
// Packagist itself — they live on their own composer repositories — so kapi
// has no description or stats to show for them even though `composer
// require` resolves them fine.
func packageDescription(description string) string {
	if description != "" {
		return description
	}
	return "No description available."
}

func (m PackagesModel) currentPackage() (packages.Package, bool) {
	if len(m.results) == 0 || m.cursor >= len(m.results) {
		return packages.Package{}, false
	}
	return m.results[m.cursor], true
}

func (m PackagesModel) findPackageByName(name string) *packages.Package {
	for _, p := range m.results {
		if p.Name == name {
			return &p
		}
	}
	for _, p := range m.defaults {
		if p.Name == name {
			return &p
		}
	}
	for _, p := range m.favorites {
		if p.Name == name {
			return &p
		}
	}
	return nil
}

func (m PackagesModel) isInCart(name string) bool {
	for _, p := range m.cart {
		if p.Name == name {
			return true
		}
	}
	return false
}

func (m *PackagesModel) toggleCart(pkg packages.Package) {
	if m.isLocked(pkg.Name) {
		m.freezeStatus = "🔒 " + pkg.Name + " identifies the " + m.framework.Name + " project and cannot be removed"
		return
	}
	for i, p := range m.cart {
		if p.Name == pkg.Name {
			m.cart = append(m.cart[:i], m.cart[i+1:]...)
			return
		}
	}
	if fd, ok := m.freezeData[pkg.Name]; ok {
		pkg.PinnedVersion = fd.Version
	}
	m.cart = append(m.cart, pkg)
}

// syncCartPins applies the current frozen versions to packages already in
// the cart, so freezing or unfreezing takes effect without re-adding them.
func (m *PackagesModel) syncCartPins() {
	cart := slices.Clone(m.cart)
	for i, p := range cart {
		cart[i].PinnedVersion = m.freezeData[p.Name].Version
	}
	m.cart = cart
}

func (m PackagesModel) isFavorite(name string) bool {
	for _, p := range m.favorites {
		if p.Name == name {
			return true
		}
	}
	return false
}

type frozenViewEntry struct {
	Name        string
	Version     string
	Note        string
	Description string
}

func (m PackagesModel) frozenPackagesList() []frozenViewEntry {
	var entries []frozenViewEntry
	seen := make(map[string]bool)
	// Collect from search results if available
	for _, p := range m.results {
		if fd, ok := m.freezeData[p.Name]; ok && !seen[p.Name] {
			seen[p.Name] = true
			entries = append(entries, frozenViewEntry{
				Name:        p.Name,
				Version:     fd.Version,
				Note:        fd.Note,
				Description: p.Description,
			})
		}
	}
	// Also from defaults
	for _, p := range m.defaults {
		if fd, ok := m.freezeData[p.Name]; ok && !seen[p.Name] {
			seen[p.Name] = true
			entries = append(entries, frozenViewEntry{
				Name:        p.Name,
				Version:     fd.Version,
				Note:        fd.Note,
				Description: p.Description,
			})
		}
	}
	// Any remaining from freezeData not in results/defaults
	for name, fd := range m.freezeData {
		if !seen[name] {
			entries = append(entries, frozenViewEntry{
				Name:    name,
				Version: fd.Version,
				Note:    fd.Note,
			})
		}
	}
	// NOTE: part of the list comes from a map; sorting keeps the order, and
	// therefore what the cursor points at, identical between renders.
	slices.SortFunc(entries, func(a, b frozenViewEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	return entries
}

// currentFrozenEntry returns the entry under the cursor in the frozen view,
// using the same filtered list as the one rendered.
func (m PackagesModel) currentFrozenEntry() (frozenViewEntry, bool) {
	entries := m.getFilteredFrozen()
	if m.freezeViewCursor < 0 || m.freezeViewCursor >= len(entries) {
		return frozenViewEntry{}, false
	}
	return entries[m.freezeViewCursor], true
}

type favoriteSavedMsg struct {
	err error
}

// favoritesSave orders favorite writes: commands run concurrently, so a slow
// write of an older toggle must not overwrite a newer one.
var favoritesSave struct {
	mu      sync.Mutex
	nextSeq uint64
	saved   map[string]uint64
}

func (m *PackagesModel) toggleFavorite(pkg packages.Package) tea.Cmd {
	isFav := false
	for i, p := range m.favorites {
		if p.Name == pkg.Name {
			m.favorites = slices.Delete(slices.Clone(m.favorites), i, i+1)
			isFav = true
			break
		}
	}
	if !isFav {
		m.favorites = append(slices.Clone(m.favorites), pkg)
	}

	fwID := m.framework.ID
	// NOTE: the command runs in another goroutine; it gets its own copy so
	// later toggles cannot mutate the slice while it is being saved.
	newFavs := make([]config.FavoritePackage, len(m.favorites))
	for i, f := range m.favorites {
		newFavs[i] = config.FavoritePackage{Name: f.Name, Description: f.Description}
	}

	favoritesSave.mu.Lock()
	favoritesSave.nextSeq++
	seq := favoritesSave.nextSeq
	favoritesSave.mu.Unlock()

	return func() tea.Msg {
		favoritesSave.mu.Lock()
		defer favoritesSave.mu.Unlock()
		if favoritesSave.saved == nil {
			favoritesSave.saved = make(map[string]uint64)
		}
		if seq < favoritesSave.saved[fwID] {
			return favoriteSavedMsg{}
		}

		err := config.Update(func(cfg *config.Config) error {
			if cfg.Favorites == nil {
				cfg.Favorites = make(map[string][]config.FavoritePackage)
			}
			cfg.Favorites[fwID] = newFavs
			return nil
		})
		if err == nil {
			favoritesSave.saved[fwID] = seq
		}
		return favoriteSavedMsg{err: err}
	}
}

func (m PackagesModel) Update(msg tea.Msg) (PackagesModel, tea.Cmd) {
	m, cmd := m.update(msg)
	switch msg := msg.(type) {
	case coreVersionsMsg:
		m.coreVersions = msg.versions
	case compatMsg:
		if msg.err == nil {
			if m.compat == nil {
				m.compat = map[string]packages.Compat{}
			}
			m.compat[msg.name] = msg.compat
		}
	}
	return m, tea.Batch(cmd, m.requestFocusedStars(), m.requestCartCompat())
}

// focusedPackage returns the package shown in the detail panel.
func (m PackagesModel) focusedPackage() (packages.Package, bool) {
	if m.inFreezeView {
		if entry, ok := m.currentFrozenEntry(); ok {
			if pkg := m.findPackageByName(entry.Name); pkg != nil {
				return *pkg, true
			}
		}
		return packages.Package{}, false
	}
	return m.currentPackage()
}

// requestFocusedStars fetches the stars of the focused package once.
func (m *PackagesModel) requestFocusedStars() tea.Cmd {
	pkg, ok := m.focusedPackage()
	if !ok || pkg.GithubRepo == "" {
		return nil
	}
	if _, known := m.stars[pkg.GithubRepo]; known {
		return nil
	}
	if m.stars == nil {
		m.stars = make(map[string]int64)
	}
	// NOTE: 0 marks the request as in flight; the loaded value replaces it.
	m.stars[pkg.GithubRepo] = 0
	return loadStarsCmd(pkg.GithubRepo)
}

func (m PackagesModel) update(msg tea.Msg) (PackagesModel, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case defaultsLoadedMsg:
		m.loadingDefaults = false
		m.defaults = msg.results
		if m.installed != nil {
			// NOTE: installed packages come first so they can be reviewed.
			var defaults []packages.Package
			for _, d := range m.installed {
				defaults = append(defaults, packages.Package{Name: d.Name, Dev: d.Dev})
			}
			for _, p := range msg.results {
				if _, ok := m.installedDep(p.Name); !ok {
					defaults = append(defaults, p)
				}
			}
			m.defaults = defaults
		}
		if m.initialPrompt {
			m.results = m.defaults
		}

	case favoritesLoadedMsg:
		m.favorites = msg.favorites

	case debounceMsg:
		if msg.query == m.query {
			m.searching = true
			// NOTE: a newer query makes the previous search useless.
			if m.searchCancel != nil {
				m.searchCancel()
			}
			ctx, cancel := context.WithCancel(context.Background())
			m.searchCancel = cancel
			return m, searchCmd(ctx, m.query, m.isPhp)
		}

	case starsLoadedMsg:
		if m.stars == nil {
			m.stars = make(map[string]int64)
		}
		m.stars[msg.repo] = msg.stars

	case versionsLoadedMsg:
		if msg.name != m.versionsFor {
			break
		}
		m.versionsFor = ""
		switch {
		case msg.err != nil:
			m.freezeStatus = "Error: " + msg.err.Error()
		case len(msg.versions) == 0:
			m.freezeStatus = "No versions available for " + msg.name
		default:
			m.freezeStatus = ""
			m.freezeTargetName = msg.name
			m.versionList = msg.versions
			m.versionCursor = 0
			m.selectVersion = true
		}

	case searchResultMsg:
		m.searching = false
		if msg.query != m.query {
			break
		}
		m.searchErr = msg.err
		m.results = msg.results
		m.cursor = 0

	case favoriteSavedMsg:
		if msg.err != nil {
			m.freezeStatus = "Error: could not save favorites: " + msg.err.Error()
		}

	case freezeActionMsg:
		if msg.err != nil {
			m.freezeStatus = "Error: " + msg.err.Error()
		} else if msg.freezeData != nil {
			m.freezeData = msg.freezeData
			m.syncCartPins()
			if msg.action == "frozen" {
				m.freezeStatus = "❄ Frozen " + msg.name
			} else {
				m.freezeStatus = "Unfrozen " + msg.name
			}
		}

	case tea.KeyMsg:
		if m.confirmDiff {
			switch msg.String() {
			case "left", "h":
				m.confirmApply = false
			case "right", "l":
				m.confirmApply = true
			case "tab":
				m.confirmApply = !m.confirmApply
			case "esc":
				m.confirmDiff = false
			case "enter":
				m.confirmDiff = false
				m.done = m.confirmApply
			}
			return m, nil
		}
		switch msg.String() {
		case "tab":
			if m.inCartMode {
				m.inCartMode = false
			} else if m.inFavoritesMode {
				m.inFavoritesMode = false
			} else if len(m.cart) > 0 {
				m.inCartMode = true
				m.cartCursor = 0
			}

		case "ctrl+x":
			if m.inFreezeView {
				m.inFreezeView = false
			}
			if m.inFavoritesMode {
				m.inFavoritesMode = false
				break
			}
			if len(m.favorites) == 0 {
				m.freezeStatus = "No favorites yet"
				break
			}
			m.inFavoritesMode = true
			m.inCartMode = false
			m.favoritesCursor = 0
			m.query = ""
			m.queryPos = 0
			m.initialPrompt = m.query == ""
			m.searching = false
			m.freezeStatus = ""

		case "ctrl+b":
			if m.inFavoritesMode || m.inCartMode {
				break
			}
			if m.inFreezeView {
				m.inFreezeView = false
				break
			}
			if len(m.freezeData) == 0 {
				m.freezeStatus = "No frozen packages"
				break
			}
			m.inFreezeView = true
			m.freezeViewCursor = 0
			m.freezeStatus = ""

		case "ctrl+g":
			if m.inFreezeView {
				if entry, ok := m.currentFrozenEntry(); ok {
					m.freezeStatus = "Unfreezing " + entry.Name + "..."
					m.inFreezeView = false
					return m, unfreezeTuiCmd(entry.Name, m.isPhp)
				}
				break
			}
			if m.inCartMode || m.inFavoritesMode {
				break
			}
			if m.selectVersion || m.inputNote {
				break
			}
			if pkg, ok := m.currentPackage(); ok {
				if _, isFrozen := m.freezeData[pkg.Name]; isFrozen {
					m.freezeStatus = "Unfreezing " + pkg.Name + "..."
					return m, unfreezeTuiCmd(pkg.Name, m.isPhp)
				}
				m.versionsFor = pkg.Name
				m.pickingInstalled = false
				m.freezeStatus = "Loading versions of " + pkg.Name + "..."
				return m, loadVersionsCmd(pkg.Name, m.isPhp)
			}

		case "ctrl+u":
			if m.installed == nil || m.selectVersion || m.inputNote || m.inFreezeView || m.inFavoritesMode {
				break
			}
			pkg, ok := m.currentPackage()
			if m.inCartMode && m.cartCursor < len(m.cart) {
				pkg, ok = m.cart[m.cartCursor], true
			}
			if !ok {
				break
			}
			if _, installed := m.installedDep(pkg.Name); !installed || !m.isInCart(pkg.Name) {
				m.freezeStatus = "Only installed packages can change version"
				break
			}
			m.versionsFor = pkg.Name
			m.pickingInstalled = true
			m.freezeStatus = "Loading versions of " + pkg.Name + "..."
			return m, loadVersionsCmd(pkg.Name, m.isPhp)

		case "esc":
			if m.inputNote {
				m.inputNote = false
				m.noteBuffer = ""
				break
			}
			if m.selectVersion {
				m.selectVersion = false
				m.versionList = nil
				m.freezeTargetName = ""
				break
			}
			if m.inFreezeView {
				if m.query != "" {
					m.query = ""
					m.queryPos = 0
				} else {
					m.inFreezeView = false
				}
				break
			}
			if m.inCartMode || m.inFavoritesMode {
				m.inCartMode = false
				m.inFavoritesMode = false
			} else if m.query != "" {
				m.query = ""
				m.queryPos = 0
				m.results = m.defaults
				m.searching = false
				m.searchErr = nil
				m.initialPrompt = true
				m.cursor = 0
			} else if m.savedCart != nil {
				m.cart = append([]packages.Package{}, m.savedCart...)
				m.backCancelled = true
			} else {
				m.backPressed = true
			}
		case "enter":
			if m.inputNote {
				ver := m.versionList[m.versionCursor]
				m.inputNote = false
				m.selectVersion = false
				m.versionList = nil
				name := m.freezeTargetName
				note := strings.TrimSpace(m.noteBuffer)
				m.noteBuffer = ""
				m.freezeTargetName = ""
				m.freezeStatus = "Freezing " + name + "..."
				return m, freezeTuiCmd(name, ver, note, m.isPhp)
			}
			if m.selectVersion && m.pickingInstalled {
				name, ver := m.freezeTargetName, m.versionList[m.versionCursor]
				m.selectVersion = false
				m.versionList = nil
				m.freezeTargetName = ""
				// NOTE: lockfiles and registries disagree on the "v" prefix.
				if d, _ := m.installedDep(name); strings.TrimPrefix(ver, "v") == strings.TrimPrefix(d.Version, "v") {
					delete(m.versionPicks, name)
					m.freezeStatus = name + " stays at " + ver
				} else {
					m.versionPicks[name] = ver
					m.freezeStatus = name + " → " + ver
				}
				break
			}
			if m.selectVersion {
				if len(m.versionList) > 0 && m.versionCursor < len(m.versionList) {
					m.selectVersion = false
					m.inputNote = true
					m.noteBuffer = ""
				}
				break
			}
			if m.installed != nil && len(m.diffLines()) > 0 {
				m.confirmDiff = true
				m.confirmApply = false
				break
			}
			m.done = true
		case " ":
			if m.inFreezeView {
				if entry, ok := m.currentFrozenEntry(); ok {
					name := entry.Name
					desc := entry.Description
					pkg := packages.Package{Name: name, Description: desc}
					if fd, ok := m.freezeData[name]; ok {
						pkg.PinnedVersion = fd.Version
					}
					m.toggleCart(pkg)
				}
				break
			}
			if m.inCartMode {
				if len(m.cart) > 0 {
					pkg := m.cart[m.cartCursor]
					m.toggleCart(pkg)
					if m.cartCursor >= len(m.cart) {
						m.cartCursor = len(m.cart) - 1
					}
					if m.cartCursor < 0 {
						m.cartCursor = 0
					}
					if len(m.cart) == 0 {
						m.inCartMode = false
					}
				}
			} else if m.inFavoritesMode {
				favs := m.getFilteredFavorites()
				if len(favs) > 0 && m.favoritesCursor < len(favs) {
					pkg := favs[m.favoritesCursor]
					m.toggleCart(pkg)
				}
			} else {
				if pkg, ok := m.currentPackage(); ok {
					m.toggleCart(pkg)
				}
			}
		case "ctrl+f":
			if m.inFreezeView {
				if entry, ok := m.currentFrozenEntry(); ok {
					if m.isFavorite(entry.Name) {
						m.freezeStatus = "Unfavorited " + entry.Name
					} else {
						m.freezeStatus = "★ Favorited " + entry.Name
					}
					pkg := packages.Package{Name: entry.Name, Description: entry.Description}
					return m, m.toggleFavorite(pkg)
				}
				break
			}
			if m.inFavoritesMode {
				favs := m.getFilteredFavorites()
				if len(favs) > 0 && m.favoritesCursor < len(favs) {
					pkg := favs[m.favoritesCursor]
					if m.isFavorite(pkg.Name) {
						m.freezeStatus = "Unfavorited " + pkg.Name
					} else {
						m.freezeStatus = "★ Favorited " + pkg.Name
					}
					cmd := m.toggleFavorite(pkg)
					favs = m.getFilteredFavorites()
					if m.favoritesCursor >= len(favs) {
						m.favoritesCursor = len(favs) - 1
					}
					if m.favoritesCursor < 0 {
						m.favoritesCursor = 0
					}
					return m, cmd
				}
			} else if m.inCartMode {
				if len(m.cart) > 0 {
					pkg := m.cart[m.cartCursor]
					if m.isFavorite(pkg.Name) {
						m.freezeStatus = "Unfavorited " + pkg.Name
					} else {
						m.freezeStatus = "★ Favorited " + pkg.Name
					}
					return m, m.toggleFavorite(pkg)
				}
			} else {
				if pkg, ok := m.currentPackage(); ok {
					if m.isFavorite(pkg.Name) {
						m.freezeStatus = "Unfavorited " + pkg.Name
					} else {
						m.freezeStatus = "★ Favorited " + pkg.Name
					}
					return m, m.toggleFavorite(pkg)
				}
			}
		case "up", "k":
			if m.selectVersion {
				if m.versionCursor > 0 {
					m.versionCursor--
				}
				break
			}
			if msg.String() == "k" && !m.inCartMode && !m.inFavoritesMode && !m.inFreezeView && !m.inputNote {
				runes := []rune(m.query)
				m.query = string(append(runes[:m.queryPos], append([]rune{'k'}, runes[m.queryPos:]...)...))
				m.queryPos++
				m.initialPrompt = false
				m.searching = true
				m.cursor = 0
				return m, debounceCmd(m.query)
			}
			if m.inFreezeView {
				if m.freezeViewCursor > 0 {
					m.freezeViewCursor--
				}
			} else if m.inCartMode {
				if m.cartCursor > 0 {
					m.cartCursor--
				}
			} else if m.inFavoritesMode {
				if m.favoritesCursor > 0 {
					m.favoritesCursor--
				}
			} else {
				if m.cursor > 0 {
					m.cursor--
				}
			}
		case "down", "j":
			if m.selectVersion {
				if m.versionCursor < len(m.versionList)-1 {
					m.versionCursor++
				}
				break
			}
			if msg.String() == "j" && !m.inCartMode && !m.inFavoritesMode && !m.inFreezeView && !m.inputNote {
				runes := []rune(m.query)
				m.query = string(append(runes[:m.queryPos], append([]rune{'j'}, runes[m.queryPos:]...)...))
				m.queryPos++
				m.initialPrompt = false
				m.searching = true
				m.cursor = 0
				return m, debounceCmd(m.query)
			}
			if m.inFreezeView {
				frozenEntries := m.getFilteredFrozen()
				if m.freezeViewCursor < len(frozenEntries)-1 {
					m.freezeViewCursor++
				}
			} else if m.inCartMode {
				if m.cartCursor < len(m.cart)-1 {
					m.cartCursor++
				}
			} else if m.inFavoritesMode {
				favs := m.getFilteredFavorites()
				if m.favoritesCursor < len(favs)-1 {
					m.favoritesCursor++
				}
			} else {
				if m.cursor < len(m.results)-1 {
					m.cursor++
				}
			}
		case "left":
			if !m.inCartMode && m.queryPos > 0 {
				m.queryPos--
			}
		case "right":
			if !m.inCartMode {
				runes := []rune(m.query)
				if m.queryPos < len(runes) {
					m.queryPos++
				}
			}
		case "backspace":
			if m.inputNote {
				runes := []rune(m.noteBuffer)
				if len(runes) > 0 {
					m.noteBuffer = string(runes[:len(runes)-1])
				}
				break
			}
			if m.inCartMode {
				break
			}
			runes := []rune(m.query)
			if m.queryPos > 0 {
				m.query = string(append(runes[:m.queryPos-1], runes[m.queryPos:]...))
				m.queryPos--
				m.initialPrompt = m.query == ""
				if m.query == "" && !m.inFreezeView {
					m.results = m.defaults
					m.searching = false
					m.searchErr = nil
					m.cursor = 0
				} else if !m.inFreezeView {
					return m, debounceCmd(m.query)
				}
			}
		case "delete":
			if m.inputNote {
				break
			}
			m.inCartMode = false
			runes := []rune(m.query)
			if m.queryPos < len(runes) {
				m.query = string(append(runes[:m.queryPos], runes[m.queryPos+1:]...))
				m.initialPrompt = m.query == ""
				if m.query == "" && !m.inFreezeView {
					m.results = m.defaults
					m.searching = false
					m.searchErr = nil
					m.cursor = 0
				} else if !m.inFreezeView {
					return m, debounceCmd(m.query)
				}
			}
		default:
			if m.inputNote {
				if len(msg.Runes) > 0 {
					m.noteBuffer += string(msg.Runes)
				}
				break
			}
			if len(msg.Runes) > 0 {
				m.inCartMode = false
				runes := []rune(m.query)
				m.query = string(append(runes[:m.queryPos], append(msg.Runes, runes[m.queryPos:]...)...))
				m.queryPos += len(msg.Runes)
				m.initialPrompt = false
				if !m.inFreezeView {
					m.searching = true
					m.cursor = 0
					return m, debounceCmd(m.query)
				}
			}
		}
	}

	if m.inFreezeView {
		if n := len(m.getFilteredFrozen()); m.freezeViewCursor >= n {
			m.freezeViewCursor = max(n-1, 0)
		}
	}

	return m, nil
}

func (m PackagesModel) View() string {
	var sb strings.Builder

	sb.WriteString("\n")
	sb.WriteString(styles.TitleStyle.Render("  Additional packages") + "\n")
	sb.WriteString(styles.DimStyle.Render("  "+m.framework.Label()+"  ·  "+truncatePath(m.targetDir)) + "\n")
	sb.WriteString("\n")

	if m.confirmDiff {
		sb.WriteString(styles.MutedStyle.Render("  Apply these changes to the project?") + "\n\n")
		for _, line := range m.diffLines() {
			sb.WriteString("    " + line + "\n")
		}
		sb.WriteString("\n")
		cancel, apply := styles.SelectedStyle.Render("cancel"), styles.DimStyle.Render("apply")
		if m.confirmApply {
			cancel, apply = styles.DimStyle.Render("cancel"), styles.SelectedStyle.Render("apply")
		}
		sb.WriteString(styles.CursorStyle.Render("  ❯❯") + "  " + cancel + styles.DimStyle.Render("  ·  ") + apply + "\n\n")
		sb.WriteString(styles.MutedStyle.Render("  [←→] choose   [↵] confirm   [esc] back") + "\n")
		return sb.String()
	}

	listWidth, panelWidth := layoutWidths(m.width)

	boxHeight := 19
	packagesVisible := 15

	leftCol := m.renderList(packagesVisible, listWidth)
	rightCol := m.renderDetail(panelWidth)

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

	if m.inputNote {
		prompt := styles.MutedStyle.Render("  Reason for freezing " + m.freezeTargetName + ": ")
		input := styles.TitleStyle.Render(m.noteBuffer)
		if m.noteBuffer == "" {
			input = styles.DimStyle.Render("type and press enter…") + styles.TitleStyle.Render("_")
		}
		sb.WriteString(prompt + "\n")
		sb.WriteString("  " + input + "\n\n")
	}

	confirm := m.confirmHint()
	var hints string
	if m.inFreezeView {
		hints = "  [↑↓] navigate   [space] toggle   [ctrl+f] favorite   [ctrl+g] unfreeze   [ctrl+b] close   [esc] back   [ctrl+c] quit"
	} else if m.inCartMode {
		hints = "  [↑↓] navigate cart   [space] remove   [ctrl+f] favorite   [tab] focus search   [ctrl+x] favorites   " + confirm + "   [ctrl+c] quit"
	} else if m.inFavoritesMode {
		hints = "  [↑↓] navigate   [space] toggle   [ctrl+f] remove   [tab] focus cart   [ctrl+x] close   " + confirm + "   [ctrl+c] quit"
	} else if m.selectVersion {
		hints = "  [↑↓] choose version   [enter] confirm   [esc] cancel"
	} else if m.inputNote {
		hints = "  [enter] confirm   [esc] skip"
	} else {
		hints = "  [↑↓] navigate   [space] toggle   [ctrl+f] fav   [tab] focus cart   [ctrl+x] favs   [ctrl+b] frozen   [ctrl+g] freeze   " + confirm + "   [ctrl+c] quit"
		if m.query != "" {
			hints = "  [↑↓] navigate   [space] toggle   [ctrl+f] fav   [tab] focus cart   [ctrl+x] favs   [ctrl+b] frozen   [ctrl+g] freeze   [esc] clear   " + confirm + "   [ctrl+c] quit"
		}
	}
	if m.installed != nil && !m.selectVersion && !m.inputNote && !m.inFreezeView && !m.inFavoritesMode {
		hints = strings.Replace(hints, "   "+confirm, "   [ctrl+u] version   "+confirm, 1)
	}
	sb.WriteString(styles.MutedStyle.Render(hints) + "\n")

	if m.freezeStatus != "" {
		sb.WriteString(styles.SubtitleStyle.Render("  "+m.freezeStatus) + "\n")
	}

	return sb.String()
}

func (m PackagesModel) renderList(visible, listWidth int) string {
	var sb strings.Builder

	sepWidth := listWidth - 2

	if m.inFreezeView {
		sb.WriteString(styles.SelectedStyle.Render(fmt.Sprintf(" Frozen (%d)", len(m.freezeData))) + "\n")
		if m.query == "" {
			sb.WriteString(styles.MutedStyle.Render(" Search: ") + styles.DimStyle.Render("type to filter…") + styles.TitleStyle.Render("_") + "\n")
		} else {
			sb.WriteString(styles.MutedStyle.Render(" Search: ") + renderTextInput(m.query, m.queryPos) + "\n")
		}
		separator := styles.DimStyle.Render(strings.Repeat("─", sepWidth))
		sb.WriteString(separator + "\n")

		entries := m.getFilteredFrozen()
		if len(entries) == 0 {
			sb.WriteString(styles.DimStyle.Render(" No frozen packages.") + "\n")
			return sb.String()
		}

		total := len(entries)
		windowStart, windowEnd := scrollWindow(m.freezeViewCursor, total, visible)

		if windowStart > 0 {
			sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("    ↑ %d more", windowStart)) + "\n")
		}
		if windowEnd > total {
			windowEnd = total
		}

		for i, entry := range entries[windowStart:windowEnd] {
			absIdx := windowStart + i
			inCart := m.isInCart(entry.Name)

			var checkbox string
			if inCart {
				checkbox = styles.SelectedStyle.Render("[x]")
			} else {
				checkbox = styles.DimStyle.Render("[ ]")
			}

			isFav := m.isFavorite(entry.Name)
			var favIcon string
			if isFav {
				favIcon = styles.SelectedStyle.Render(" ★")
			} else {
				favIcon = "  "
			}

			if absIdx == m.freezeViewCursor {
				label := styles.SelectedStyle.Render(entry.Name)
				line := fmt.Sprintf(" %s %s%s", checkbox, label, favIcon)
				sb.WriteString(styles.CursorStyle.Render(" ❯❯") + line + "\n")
			} else {
				label := styles.DimStyle.Render(entry.Name)
				line := fmt.Sprintf("    %s %s%s", checkbox, label, favIcon)
				sb.WriteString(line + "\n")
			}
		}

		if windowEnd < total {
			sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("    ↓ %d more", total-windowEnd)) + "\n")
		}

		return sb.String()
	}

	if m.inFavoritesMode {
		sb.WriteString(styles.SelectedStyle.Render(fmt.Sprintf(" Favorites (%d)", len(m.favorites))) + "\n")
		if m.query == "" {
			sb.WriteString(styles.MutedStyle.Render(" Search favs: ") + styles.DimStyle.Render("type to filter…") + styles.TitleStyle.Render("_") + "\n")
		} else {
			sb.WriteString(styles.MutedStyle.Render(" Search favs: ") + renderTextInput(m.query, m.queryPos) + "\n")
		}
		separator := styles.DimStyle.Render(strings.Repeat("─", sepWidth))
		sb.WriteString(separator + "\n")

		favs := m.getFilteredFavorites()
		if len(favs) == 0 {
			sb.WriteString(styles.DimStyle.Render(" No matching favorites.") + "\n")
			return sb.String()
		}

		total := len(favs)
		windowStart, windowEnd := scrollWindow(m.favoritesCursor, total, visible)

		if windowStart > 0 {
			sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("    ↑ %d more", windowStart)) + "\n")
		}

		if windowEnd > total {
			windowEnd = total
		}

		for i, pkg := range favs[windowStart:windowEnd] {
			absIdx := windowStart + i
			inCart := m.isInCart(pkg.Name)

			var checkbox string
			if inCart {
				checkbox = styles.SelectedStyle.Render("[x]")
			} else {
				checkbox = styles.DimStyle.Render("[ ]")
			}

			favIcon := styles.SelectedStyle.Render(" ★")

			frozenBadge := ""
			if _, ok := m.freezeData[pkg.Name]; ok {
				frozenBadge = styles.MutedStyle.Render(" ❄")
			}

			if absIdx == m.favoritesCursor {
				cur := styles.CursorStyle.Render(" ❯❯")
				label := styles.SelectedStyle.Render(pkg.Name)
				line := fmt.Sprintf("%s %s %s%s%s", cur, checkbox, label, favIcon, frozenBadge)
				sb.WriteString(lipgloss.NewStyle().Width(listWidth).Render(line) + "\n")
			} else {
				label := styles.DimStyle.Render(pkg.Name)
				line := fmt.Sprintf("    %s %s%s%s", checkbox, label, favIcon, frozenBadge)
				sb.WriteString(lipgloss.NewStyle().Width(listWidth).Render(line) + "\n")
			}
		}

		if windowEnd < total {
			sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("    ↓ %d more", total-windowEnd)) + "\n")
		}

		return sb.String()
	}

	if m.query == "" {
		sb.WriteString(styles.MutedStyle.Render(" Search: ") +
			styles.DimStyle.Render("type to search…") +
			styles.TitleStyle.Render("_") + "\n")
	} else {
		sb.WriteString(styles.MutedStyle.Render(" Search: ") +
			renderTextInput(m.query, m.queryPos) + "\n")
	}

	separator := styles.DimStyle.Render(strings.Repeat("─", sepWidth))
	sb.WriteString(separator + "\n")

	if m.loadingDefaults && m.initialPrompt {
		sb.WriteString(styles.DimStyle.Render(" Loading popular packages…") + "\n")
		return sb.String()
	}

	if m.initialPrompt && len(m.results) == 0 {
		sb.WriteString(styles.DimStyle.Render(" Start typing to search…") + "\n")
		return sb.String()
	}

	if m.searching {
		sb.WriteString(styles.DimStyle.Render(" Searching…") + "\n")
		return sb.String()
	}

	if m.searchErr != nil {
		sb.WriteString(styles.ErrorStyle.Render(" Search failed") + "\n")
		return sb.String()
	}

	if len(m.results) == 0 {
		sb.WriteString(styles.DimStyle.Render(" No results") + "\n")
		return sb.String()
	}

	total := len(m.results)
	windowStart, windowEnd := scrollWindow(m.cursor, total, visible)

	if windowStart > 0 {
		sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("    ↑ %d more", windowStart)) + "\n")
	}

	for i, pkg := range m.results[windowStart:windowEnd] {
		absIdx := windowStart + i
		inCart := m.isInCart(pkg.Name)

		var checkbox string
		if inCart {
			checkbox = styles.SelectedStyle.Render("[x]")
		} else {
			checkbox = styles.DimStyle.Render("[ ]")
		}

		isFav := m.isFavorite(pkg.Name)
		var favIcon string
		if isFav {
			favIcon = styles.SelectedStyle.Render(" ★")
		} else {
			favIcon = "  "
		}

		frozenBadge := ""
		if _, ok := m.freezeData[pkg.Name]; ok {
			frozenBadge = styles.MutedStyle.Render(" ❄")
		}

		if absIdx == m.cursor {
			var cur string
			if m.inCartMode || m.inFavoritesMode {
				cur = styles.DimStyle.Render(" ❯❯")
			} else {
				cur = styles.CursorStyle.Render(" ❯❯")
			}
			label := styles.SelectedStyle.Render(pkg.Name) + m.installedSuffix(pkg.Name)
			line := fmt.Sprintf("%s %s %s%s%s", cur, checkbox, label, favIcon, frozenBadge)
			sb.WriteString(lipgloss.NewStyle().Width(listWidth).Render(line) + "\n")
		} else {
			label := styles.DimStyle.Render(pkg.Name) + m.installedSuffix(pkg.Name)
			line := fmt.Sprintf("    %s %s%s%s", checkbox, label, favIcon, frozenBadge)
			sb.WriteString(lipgloss.NewStyle().Width(listWidth).Render(line) + "\n")
		}
	}

	if windowEnd < total {
		sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("    ↓ %d more", total-windowEnd)) + "\n")
	}

	return sb.String()
}

func (m PackagesModel) renderDetail(panelWidth int) string {
	var sb strings.Builder

	if m.selectVersion {
		sb.WriteString(styles.TitleStyle.Render("Select version for "+m.freezeTargetName) + "\n")
		sb.WriteString("\n")
		total := len(m.versionList)
		visible := 12
		windowStart, windowEnd := scrollWindow(m.versionCursor, total, visible)
		if windowStart > 0 {
			sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("    ↑ %d more", windowStart)) + "\n")
		}
		if windowEnd > total {
			windowEnd = total
		}
		for i, ver := range m.versionList[windowStart:windowEnd] {
			absIdx := windowStart + i
			if absIdx == m.versionCursor {
				sb.WriteString(styles.CursorStyle.Render(" ❯❯ ") + styles.SelectedStyle.Render(ver) + "\n")
			} else {
				sb.WriteString(styles.DimStyle.Render("    ") + ver + "\n")
			}
		}
		if windowEnd < total {
			sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("    ↓ %d more", total-windowEnd)) + "\n")
		}
		return sb.String()
	}

	if m.inFreezeView {
		if entry, ok := m.currentFrozenEntry(); ok {
			pkg := m.findPackageByName(entry.Name)
			if pkg != nil {
				sb.WriteString(styles.TitleStyle.Render(pkg.Name) + "\n")
				sb.WriteString(styles.DimStyle.Render(packageDescription(pkg.Description)) + "\n")
				sb.WriteString("\n")
				sb.WriteString(styles.MutedStyle.Render("Version  ") + styles.SelectedStyle.Render(entry.Version) + styles.MutedStyle.Render("  🔒") + "\n")
				if entry.Note != "" {
					sb.WriteString(styles.MutedStyle.Render("Note     ") + styles.DimStyle.Render(entry.Note) + "\n")
				}
				if stars := m.stars[pkg.GithubRepo]; stars > 0 {
					sb.WriteString(styles.MutedStyle.Render("Stars    ") + styles.SubtitleStyle.Render(formatNum(stars)) + "\n")
				}
				if pkg.Weekly > 0 {
					label := "Weekly   "
					if m.isPhp {
						label = "Total    "
					}
					sb.WriteString(styles.MutedStyle.Render(label) + styles.MutedStyle.Render(formatNum(pkg.Weekly)) + "\n")
				}
				if pkg.GithubRepo != "" {
					sb.WriteString("\n" + styles.LinkStyle.Render("github.com/"+pkg.GithubRepo) + "\n")
				}
			} else {
				sb.WriteString(styles.TitleStyle.Render(entry.Name) + "\n")
				sb.WriteString(styles.MutedStyle.Render("Version  ") + styles.SelectedStyle.Render(entry.Version) + styles.MutedStyle.Render("  🔒") + "\n")
				if entry.Note != "" {
					sb.WriteString(styles.MutedStyle.Render("Note     ") + styles.DimStyle.Render(entry.Note) + "\n")
				}
			}
		} else {
			sb.WriteString(styles.DimStyle.Render("No frozen packages") + "\n")
		}

		sb.WriteString("\n")
		separator := styles.DimStyle.Render(strings.Repeat("─", panelWidth-4))
		sb.WriteString(separator + "\n")

		cartLabel := fmt.Sprintf("Cart (%d)", len(m.cart))
		if m.inCartMode {
			cartLabel = styles.SelectedStyle.Render(cartLabel)
		} else {
			cartLabel = styles.MutedStyle.Render(cartLabel)
		}
		sb.WriteString(cartLabel + "\n")

		if len(m.cart) == 0 {
			sb.WriteString(styles.DimStyle.Render("  empty") + "\n")
		} else {
			const visibleCart = 6
			total := len(m.cart)
			windowStart, windowEnd := scrollWindow(m.cartCursor, total, visibleCart)
			if windowStart > 0 {
				sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("  ↑ %d more", windowStart)) + "\n")
			}
			for i, p := range m.cart[windowStart:windowEnd] {
				absIdx := windowStart + i
				if m.inCartMode && absIdx == m.cartCursor {
					cur := styles.CursorStyle.Render("❯")
					fmt.Fprintf(&sb, "%s %s%s\n", cur, styles.SelectedStyle.Render("· "+p.Name), m.installedSuffix(p.Name)+m.compatMark(p.Name))
				} else {
					sb.WriteString(styles.SelectedStyle.Render("  · ") + styles.DimStyle.Render(p.Name) + m.installedSuffix(p.Name) + m.compatMark(p.Name) + "\n")
				}
			}
			if windowEnd < total {
				sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("  ↓ %d more", total-windowEnd)) + "\n")
			}
		}
		return sb.String()
	}

	pkg, ok := m.currentPackage()
	if ok {
		sb.WriteString(styles.TitleStyle.Render(pkg.Name) + "\n")
		sb.WriteString(styles.DimStyle.Render(packageDescription(pkg.Description)) + "\n")
		sb.WriteString("\n")
		displayVersion := ""
		fd, isFrozen := m.freezeData[pkg.Name]
		if isFrozen {
			displayVersion = fd.Version
		} else {
			displayVersion = pkg.LatestVersion
		}
		if displayVersion != "" {
			versionLabel := styles.MutedStyle.Render("Version  ") + styles.SelectedStyle.Render(displayVersion)
			if isFrozen {
				versionLabel += styles.MutedStyle.Render("  🔒")
			}
			sb.WriteString(versionLabel + "\n")
		}
		if isFrozen && fd.Note != "" {
			sb.WriteString(styles.MutedStyle.Render("Note     ") + styles.DimStyle.Render(fd.Note) + "\n")
		}
		if w := m.compatWarning(pkg.Name); w != "" {
			sb.WriteString(styles.SubtitleStyle.Render(w) + "\n")
		}
		if stars := m.stars[pkg.GithubRepo]; stars > 0 {
			sb.WriteString(styles.MutedStyle.Render("Stars    ") + styles.SubtitleStyle.Render(formatNum(stars)) + "\n")
		}
		if pkg.Weekly > 0 {
			label := "Weekly   "
			if m.isPhp {
				label = "Total    "
			}
			sb.WriteString(styles.MutedStyle.Render(label) + styles.MutedStyle.Render(formatNum(pkg.Weekly)) + "\n")
		}
		if pkg.GithubRepo != "" {
			sb.WriteString("\n" + styles.LinkStyle.Render("github.com/"+pkg.GithubRepo) + "\n")
		}
	} else {
		sb.WriteString(styles.DimStyle.Render("No package selected") + "\n")
	}

	sb.WriteString("\n")
	separator := styles.DimStyle.Render(strings.Repeat("─", panelWidth-4))
	sb.WriteString(separator + "\n")

	cartLabel := fmt.Sprintf("Cart (%d)", len(m.cart))
	if m.inCartMode {
		cartLabel = styles.SelectedStyle.Render(cartLabel)
	} else {
		cartLabel = styles.MutedStyle.Render(cartLabel)
	}

	sb.WriteString(cartLabel + "\n")

	if len(m.cart) == 0 {
		sb.WriteString(styles.DimStyle.Render("  empty") + "\n")
	} else {
		const visibleCart = 6
		total := len(m.cart)

		windowStart, windowEnd := scrollWindow(m.cartCursor, total, visibleCart)

		if windowStart > 0 {
			sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("  ↑ %d more", windowStart)) + "\n")
		}
		for i, p := range m.cart[windowStart:windowEnd] {
			absIdx := windowStart + i
			if m.inCartMode && absIdx == m.cartCursor {
				cur := styles.CursorStyle.Render("❯")
				fmt.Fprintf(&sb, "%s %s%s\n", cur, styles.SelectedStyle.Render("· "+p.Name), m.installedSuffix(p.Name)+m.compatMark(p.Name))
			} else {
				sb.WriteString(styles.SelectedStyle.Render("  · ") + styles.DimStyle.Render(p.Name) + m.installedSuffix(p.Name) + m.compatMark(p.Name) + "\n")
			}
		}
		if windowEnd < total {
			sb.WriteString(styles.DimStyle.Render(fmt.Sprintf("  ↓ %d more", total-windowEnd)) + "\n")
		}
	}

	return sb.String()
}
