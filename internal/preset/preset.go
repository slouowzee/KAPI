// Package preset converts wizard choices to and from saved presets, so the
// TUI and `kapi new` replay them the same way.
package preset

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/gitconfig"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/packages"
	"github.com/slouowzee/kapi/internal/registry"
)

const (
	REMOTE_GITHUB_PRIVATE = "github-private"
	REMOTE_GITHUB_PUBLIC  = "github-public"
	REMOTE_GITLAB_PRIVATE = "gitlab-private"
	REMOTE_GITLAB_PUBLIC  = "gitlab-public"
)

// remoteValue builds the preset value of a created repository.
func remoteValue(host string, private bool) string {
	if private {
		return host + "-private"
	}
	return host + "-public"
}

// parseRemote splits a preset remote value into its host and visibility.
func parseRemote(v string) (host string, private, ok bool) {
	switch v {
	case REMOTE_GITHUB_PRIVATE, REMOTE_GITHUB_PUBLIC, REMOTE_GITLAB_PRIVATE, REMOTE_GITLAB_PUBLIC:
		host, visibility, _ := strings.Cut(v, "-")
		return host, visibility == "private", true
	}
	return "", false, false
}

// ValidRemote reports whether v names a repository kapi can create.
func ValidRemote(v string) bool {
	_, _, ok := parseRemote(v)
	return ok
}

// Selection is everything the scaffold needs besides the directory.
type Selection struct {
	Framework registry.Framework
	Packages  []packages.Package
	Git       gitconfig.GitConfig
	PM        packagemanager.PM
	Extras    extras.Extras
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)

// ValidName reports whether name can be typed as `kapi new --preset <name>`
// without quoting.
func ValidName(name string) bool { return nameRe.MatchString(name) }

// From keeps the reusable part of a selection.
func From(s Selection) config.Preset {
	p := config.Preset{
		Framework: s.Framework.ID,
		Options:   s.Framework.Chosen,
		// NOTE: a pinned cycle is replayed as is, even once it is no longer
		// maintained: the preset reproduces the project it was made from.
		FrameworkVersion: s.Framework.Version,
		Extras:           s.Extras,
		Git: config.PresetGit{
			Init:          s.Git.InitLocal,
			Gitignore:     s.Git.UniversalGitignore,
			InitialCommit: s.Git.InitialCommit,
			Collab:        s.Git.Collab,
		},
	}
	if s.Git.CI == "github" || s.Git.CI == "gitlab" {
		p.Git.CI = s.Git.CI
	}
	// NOTE: an existing remote URL belongs to one project; only "create a
	// repository" is worth replaying.
	if s.Git.CreatesRepo() {
		p.Git.Remote = remoteValue(s.Git.RemoteHost, s.Git.RemotePrivate)
		p.Git.HTTPS = s.Git.RemoteHTTPS
	}
	if s.Framework.Ecosystem == "js" && s.PM != packagemanager.None {
		p.PackageManager = s.PM.String()
	}
	for _, pkg := range s.Packages {
		p.Packages = append(p.Packages, config.PresetPackage{Name: pkg.Name, Version: pkg.PinnedVersion})
	}
	return p
}

// detectGit is a variable so tests do not depend on the machine's repositories.
var detectGit = gitconfig.Detect

// Resolve turns a preset back into a selection for dir. A repository already
// around dir is kept as the Git screen would: its origin is reused and no
// remote is created. A JS preset without a package manager leaves PM None.
func Resolve(p config.Preset, dir string) (Selection, error) {
	fw, err := Framework(p.Framework)
	if err != nil {
		return Selection{}, err
	}
	if err := fw.Choose(p.Options); err != nil {
		return Selection{}, err
	}
	if p.FrameworkVersion != "" && fw.EOLProduct == "" {
		return Selection{}, fmt.Errorf("%s is only created at its latest version", fw.ID)
	}
	fw.Version = p.FrameworkVersion
	s := Selection{Framework: fw, Extras: p.Extras}
	if fw.Ecosystem == "js" {
		s.PM = packagemanager.Parse(p.PackageManager)
	}
	for _, pkg := range p.Packages {
		s.Packages = append(s.Packages, packages.Package{Name: pkg.Name, PinnedVersion: pkg.Version})
	}

	hasGit, remoteURL := detectGit(dir)
	s.Git = gitconfig.GitConfig{
		InitLocal:          p.Git.Init,
		HasExistingGit:     hasGit,
		UniversalGitignore: p.Git.Gitignore,
		InitialCommit:      p.Git.InitialCommit,
		Collab:             p.Git.Collab,
		CI:                 p.Git.CI,
	}
	switch {
	case !hasGit && !p.Git.Init:
		// No repository: remotes cannot be configured.
	case hasGit && remoteURL != "":
		s.Git.RemoteURL = remoteURL
		s.Git.RemoteHost = gitconfig.InferRemoteHost(remoteURL)
		s.Git.HasExistingRemote = true
	case ValidRemote(p.Git.Remote):
		s.Git.RemoteHost, s.Git.RemotePrivate, _ = parseRemote(p.Git.Remote)
		s.Git.RemoteHTTPS = p.Git.HTTPS
	}
	return s, nil
}

// Framework looks a framework up by its registry ID.
func Framework(id string) (registry.Framework, error) {
	frameworks, err := registry.Load()
	if err != nil {
		return registry.Framework{}, fmt.Errorf("load frameworks: %w", err)
	}
	for _, fw := range frameworks {
		if fw.ID == id {
			return fw, nil
		}
	}
	return registry.Framework{}, fmt.Errorf("unknown framework %q", id)
}

// Save stores p under name, replacing a preset of the same name.
func Save(name string, p config.Preset) error {
	if !ValidName(name) {
		return fmt.Errorf("invalid preset name %q: use letters, digits, '.', '_' or '-'", name)
	}
	return config.Update(func(c *config.Config) error {
		if c.Presets == nil {
			c.Presets = make(map[string]config.Preset)
		}
		c.Presets[name] = p
		return nil
	})
}

// Remove deletes the preset name and reports whether it existed.
func Remove(name string) (bool, error) {
	found := false
	err := config.Update(func(c *config.Config) error {
		if _, found = c.Presets[name]; found {
			delete(c.Presets, name)
		}
		return nil
	})
	return found, err
}

// Summary describes a preset in one line; it fails when its framework is no
// longer in the registry.
func Summary(p config.Preset) (string, error) {
	fw, err := Framework(p.Framework)
	if err != nil {
		return "", err
	}
	fw.Version, fw.Chosen = p.FrameworkVersion, p.Options
	parts := []string{fw.Label(), fmt.Sprintf("%d packages", len(p.Packages))}
	if p.PackageManager != "" {
		parts = append(parts, p.PackageManager)
	}
	if p.Git.Init {
		parts = append(parts, "git")
	}
	if p.Git.Remote != "" {
		parts = append(parts, p.Git.Remote)
	}
	if p.Git.CI != "" {
		parts = append(parts, p.Git.CI+" CI")
	}
	if extra := p.Extras.Summary(); extra != "none" {
		parts = append(parts, strings.ReplaceAll(extra, "  ·  ", " · "))
	}
	return strings.Join(parts, " · "), nil
}
