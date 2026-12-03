package gitconfig

import (
	"path/filepath"
	"strings"
)

type GitConfig struct {
	InitLocal      bool
	HasExistingGit bool

	UniversalGitignore bool
	InitialCommit      bool

	RemoteURL  string
	RemoteHost string
	// HasExistingRemote is set when RemoteURL was detected on an existing
	// repository: nothing must be created, added or pushed for it.
	HasExistingRemote bool

	RemotePrivate bool
	// RemoteHTTPS selects the HTTPS clone URL instead of SSH for a new GitHub repo.
	RemoteHTTPS bool
	RepoName    string
	Collab      bool
	CI          string
}

// CreatesGithubRepo reports whether a new GitHub repository must be created.
// RemoteHost is also inferred from a user-supplied URL, so it alone cannot
// tell "create" from "use this existing remote".
func (c GitConfig) CreatesGithubRepo() bool {
	return c.RemoteHost == "github" && c.RemoteURL == "" && !c.HasExistingRemote
}

// CreatesGitlabRepo reports whether a new GitLab project must be created.
func (c GitConfig) CreatesGitlabRepo() bool {
	return c.RemoteHost == "gitlab" && c.RemoteURL == "" && !c.HasExistingRemote
}

// CreatesRepo reports whether a new repository must be created on
// RemoteHost, GitHub or GitLab.
func (c GitConfig) CreatesRepo() bool { return c.CreatesGithubRepo() || c.CreatesGitlabRepo() }

// Summary describes the choices in one line, as the summary screen shows them.
func (c GitConfig) Summary() string {
	var parts []string
	if c.InitLocal || c.HasExistingGit {
		parts = append(parts, "local")
	}
	// NOTE: gitignore and initial commit only apply to a new repository.
	if c.InitLocal && !c.HasExistingGit {
		if c.UniversalGitignore {
			parts = append(parts, "universal gitignore")
		}
		if c.InitialCommit {
			parts = append(parts, "initial commit")
		}
	}
	switch {
	case c.CreatesRepo():
		v := c.RemoteHost
		visibility := "public"
		if c.RemotePrivate {
			visibility = "private"
		}
		if c.RemoteHTTPS {
			visibility += ", https"
		}
		v += " (" + visibility + ")"
		if c.RepoName != "" {
			v += ": " + c.RepoName
		}
		parts = append(parts, v)
	case c.RemoteURL != "":
		parts = append(parts, filepath.Base(c.RemoteURL))
	}
	if c.Collab {
		parts = append(parts, "collab")
	}
	if c.CI != "" && c.CI != "none" {
		parts = append(parts, c.CI+" CI")
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, "  ·  ")
}
