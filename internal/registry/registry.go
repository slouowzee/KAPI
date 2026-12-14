package registry

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed frameworks.json
var embeddedData []byte

type Framework struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Ecosystem        string   `json:"ecosystem"`
	Type             string   `json:"type,omitempty"`
	Description      string   `json:"description"`
	Tags             []string `json:"tags"`
	NpmPackage       string   `json:"npm_package,omitempty"`
	PackagistPackage string   `json:"packagist_package,omitempty"`
	GithubRepo       string   `json:"github_repo,omitempty"`
	Interactive      bool     `json:"interactive,omitempty"`
	// PackageManager pins the package manager of frameworks that only run
	// on one ("bun" for Elysia); the wizard then skips that choice.
	PackageManager string `json:"package_manager,omitempty"`
	// Detect lists the dependencies that identify an existing project using
	// this framework; all must be present, "a|b" accepts either.
	Detect []string `json:"detect,omitempty"`
	// VariantOf names the framework this entry is a variant of (another
	// skeleton or language of the same framework): the Framework screen
	// offers it under its parent instead of listing it. Empty display and
	// stats fields are inherited from the parent.
	VariantOf string `json:"variant_of,omitempty"`
	// Variant labels the entry among its framework's variants ("TypeScript").
	Variant string `json:"variant,omitempty"`
	// Options are creation toggles passed to the initializer; they are not
	// inherited, each variant has its own initializer.
	Options []Option `json:"options,omitempty"`
	// EOLProduct is the endoflife.date product listing the release cycles
	// this entry can be created at; empty when only the latest is offered.
	// Not inherited: a variant's initializer may not take a version.
	EOLProduct string `json:"eol_product,omitempty"`

	// Chosen lists the IDs of the options picked for this project; it is a
	// selection, not registry data.
	Chosen []string `json:"-"`
	// Version is the release cycle picked for this project ("7.4", "12");
	// empty means the latest. It is a selection, not registry data.
	Version string `json:"-"`
}

// Option is a creation toggle: its Args are appended to the initializer's
// command line when it is chosen.
type Option struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	Args  []string `json:"args"`
}

// Label is the framework name with its variant and chosen options, for
// summaries.
func (f Framework) Label() string {
	label := f.Name
	if f.Version != "" {
		label += " " + f.Version
	}
	if f.Variant != "" {
		label += " · " + f.Variant
	}
	var opts []string
	for _, o := range f.chosenOptions() {
		opts = append(opts, o.Label)
	}
	if len(opts) > 0 {
		label += " (" + strings.Join(opts, ", ") + ")"
	}
	return label
}

// OptionArgs returns the arguments of the chosen options, in registry order.
func (f Framework) OptionArgs() []string {
	var args []string
	for _, o := range f.chosenOptions() {
		args = append(args, o.Args...)
	}
	return args
}

func (f Framework) chosenOptions() []Option {
	var out []Option
	for _, o := range f.Options {
		if slices.Contains(f.Chosen, o.ID) {
			out = append(out, o)
		}
	}
	return out
}

// Choose sets the chosen options, rejecting IDs the framework does not have.
func (f *Framework) Choose(ids []string) error {
	for _, id := range ids {
		if !slices.ContainsFunc(f.Options, func(o Option) bool { return o.ID == id }) {
			var known []string
			for _, o := range f.Options {
				known = append(known, o.ID)
			}
			if len(known) == 0 {
				return fmt.Errorf("%s has no options", f.ID)
			}
			return fmt.Errorf("unknown option %q for %s: use %s", id, f.ID, strings.Join(known, ", "))
		}
	}
	f.Chosen = ids
	return nil
}

// Variants returns the parent framework followed by its variants, in
// registry order; a framework without variants yields nothing.
func Variants(all []Framework, parentID string) []Framework {
	var out []Framework
	for _, f := range all {
		if f.VariantOf == parentID {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil
	}
	for _, f := range all {
		if f.ID == parentID {
			return append([]Framework{f}, out...)
		}
	}
	return nil
}

type registryPayload struct {
	Frameworks []Framework `json:"frameworks"`
}

func Load() ([]Framework, error) {
	var payload registryPayload
	if err := json.Unmarshal(embeddedData, &payload); err != nil {
		return nil, err
	}
	byID := make(map[string]Framework, len(payload.Frameworks))
	for _, f := range payload.Frameworks {
		byID[f.ID] = f
	}
	for i, f := range payload.Frameworks {
		if f.VariantOf != "" {
			payload.Frameworks[i] = inherit(f, byID[f.VariantOf])
		}
	}
	return payload.Frameworks, nil
}

// inherit fills the display and stats fields a variant leaves empty. Detect,
// Interactive and PackageManager are not inherited: they describe how this
// variant is created and recognized.
func inherit(v, parent Framework) Framework {
	fill := func(dst *string, src string) {
		if *dst == "" {
			*dst = src
		}
	}
	fill(&v.Name, parent.Name)
	fill(&v.Ecosystem, parent.Ecosystem)
	fill(&v.Type, parent.Type)
	fill(&v.Description, parent.Description)
	fill(&v.NpmPackage, parent.NpmPackage)
	fill(&v.PackagistPackage, parent.PackagistPackage)
	fill(&v.GithubRepo, parent.GithubRepo)
	if v.Tags == nil {
		v.Tags = parent.Tags
	}
	return v
}

// DetectProjectFramework returns the framework of the project in dir for the
// given ecosystem ("php" or "js"), based on its composer.json or package.json
// dependencies. Full frameworks win over the libraries they are built on
// (a Remix app also depends on react and vite), then the most specific match.
func DetectProjectFramework(dir, ecosystem string) (Framework, bool) {
	deps := projectDependencies(dir, ecosystem)
	if len(deps) == 0 {
		return Framework{}, false
	}
	frameworks, err := Load()
	if err != nil {
		return Framework{}, false
	}

	var best Framework
	found := false
	for _, fw := range frameworks {
		if fw.Ecosystem != ecosystem || !matchesAll(fw.Detect, deps) {
			continue
		}
		if !found || betterMatch(fw, best) {
			best, found = fw, true
		}
	}
	return best, found
}

func betterMatch(candidate, current Framework) bool {
	candidateLib, currentLib := candidate.Type == "library", current.Type == "library"
	if candidateLib != currentLib {
		return !candidateLib
	}
	return len(candidate.Detect) > len(current.Detect)
}

func matchesAll(detect []string, deps map[string]struct{}) bool {
	if len(detect) == 0 {
		return false
	}
	for _, rule := range detect {
		matched := false
		for _, name := range strings.Split(rule, "|") {
			if _, ok := deps[name]; ok {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// Dependency is a direct dependency declared in a project manifest.
type Dependency struct {
	Name       string
	Constraint string
	// Version is the installed version when cheaply known (node_modules or
	// composer.lock), otherwise empty.
	Version string
	Dev     bool
}

// Identifies reports whether name is one of the dependencies that identify
// the framework (its Detect rules).
func (fw Framework) Identifies(name string) bool {
	for _, rule := range fw.Detect {
		if slices.Contains(strings.Split(rule, "|"), name) {
			return true
		}
	}
	return false
}

// ProjectDependencies returns the direct dependencies of the project in dir,
// sorted by name. Composer platform requirements (php, ext-*…) are skipped.
func ProjectDependencies(dir, ecosystem string) []Dependency {
	file, sections := "package.json", []string{"dependencies", "devDependencies"}
	if ecosystem == "php" {
		file, sections = "composer.json", []string{"require", "require-dev"}
	}
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return nil
	}
	var manifest map[string]json.RawMessage
	if json.Unmarshal(data, &manifest) != nil {
		return nil
	}
	var locked map[string]string
	if ecosystem == "php" {
		locked = composerLockVersions(dir)
	}
	var deps []Dependency
	for i, section := range sections {
		var names map[string]json.RawMessage
		if json.Unmarshal(manifest[section], &names) != nil {
			continue
		}
		for name, raw := range names {
			if ecosystem == "php" && isPlatformPackage(name) {
				continue
			}
			var constraint string
			_ = json.Unmarshal(raw, &constraint)
			version := locked[name]
			if ecosystem != "php" {
				version = nodeModulesVersion(dir, name)
			}
			deps = append(deps, Dependency{Name: name, Constraint: constraint, Version: version, Dev: i == 1})
		}
	}
	slices.SortFunc(deps, func(a, b Dependency) int { return strings.Compare(a.Name, b.Name) })
	return deps
}

func isPlatformPackage(name string) bool {
	return name == "php" || name == "composer-plugin-api" || strings.HasPrefix(name, "ext-") || strings.HasPrefix(name, "lib-")
}

// nodeModulesVersion reads the installed version from node_modules, which
// works whatever the package manager (Yarn PnP excepted).
func nodeModulesVersion(dir, name string) string {
	data, err := os.ReadFile(filepath.Join(dir, "node_modules", filepath.FromSlash(name), "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(data, &pkg)
	return pkg.Version
}

func composerLockVersions(dir string) map[string]string {
	data, err := os.ReadFile(filepath.Join(dir, "composer.lock"))
	if err != nil {
		return nil
	}
	type lockPackage struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	var lock struct {
		Packages    []lockPackage `json:"packages"`
		PackagesDev []lockPackage `json:"packages-dev"`
	}
	if json.Unmarshal(data, &lock) != nil {
		return nil
	}
	versions := make(map[string]string)
	for _, p := range append(lock.Packages, lock.PackagesDev...) {
		versions[p.Name] = p.Version
	}
	return versions
}

func projectDependencies(dir, ecosystem string) map[string]struct{} {
	deps := make(map[string]struct{})
	for _, d := range ProjectDependencies(dir, ecosystem) {
		deps[d.Name] = struct{}{}
	}
	return deps
}
