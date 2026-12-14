package scaffold

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/gitconfig"
	"github.com/slouowzee/kapi/internal/gitlab"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/registry"
	"github.com/slouowzee/kapi/internal/semver"
)

// Issue is a problem detected before scaffolding. Blocking issues would make
// a step fail; the others are warnings.
type Issue struct {
	Blocking bool
	Message  string
}

type preflightEnv struct {
	lookPath  func(file string) (string, error)
	gitConfig func(dir, key string) string
	token     func() string
	scopes    func(ctx context.Context) (config.TokenScopes, error)

	gitlabToken  func() string
	gitlabScopes func(ctx context.Context, token string) ([]string, error)

	// runtime and localVersion check the PHP or Node version the framework
	// needs; the check is skipped when either is nil.
	runtime      func(ctx context.Context, fw registry.Framework, pm packagemanager.PM) (tool, constraint string, err error)
	localVersion func(tool string) string
}

var defaultPreflightEnv = preflightEnv{
	lookPath:  exec.LookPath,
	gitConfig: gitConfigValue,
	token:     config.GithubToken,
	scopes:    config.FetchTokenScopes,

	gitlabToken:  config.GitlabToken,
	gitlabScopes: gitlab.FetchScopes,

	runtime:      runtimeRequirement,
	localVersion: localVersion,
}

func gitConfigValue(dir, key string) string {
	c := exec.Command("git", "config", "--get", key)
	c.Dir = dir
	out, err := c.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Preflight checks what the planned steps need so problems are reported on
// the summary instead of failing halfway through scaffolding.
func Preflight(ctx context.Context, targetDir string, fw registry.Framework, gitCfg gitconfig.GitConfig, pm packagemanager.PM, withPackages bool) []Issue {
	return preflight(ctx, defaultPreflightEnv, targetDir, fw, gitCfg, pm, withPackages)
}

func preflight(ctx context.Context, env preflightEnv, targetDir string, fw registry.Framework, gitCfg gitconfig.GitConfig, pm packagemanager.PM, withPackages bool) []Issue {
	var issues []Issue
	blocking := func(format string, args ...any) {
		issues = append(issues, Issue{Blocking: true, Message: fmt.Sprintf(format, args...)})
	}
	warning := func(format string, args ...any) {
		issues = append(issues, Issue{Message: fmt.Sprintf(format, args...)})
	}

	if staging := jsStagingDir(fw, targetDir); staging != "" && stagingConflict(staging, targetDir) {
		blocking("%s already exists: the project is created there before being moved to %s", staging, filepath.Base(targetDir))
	}

	for _, tool := range requiredTools(fw, gitCfg, pm, withPackages) {
		if _, err := env.lookPath(tool); err != nil {
			blocking("%s is not installed or not in PATH", tool)
		}
	}

	if issue, ok := checkRuntime(ctx, env, fw, pm); ok {
		issues = append(issues, issue)
	}

	if info, err := os.Stat(targetDir); err == nil {
		if !info.IsDir() {
			blocking("%s exists and is not a directory", targetDir)
		} else if entries, err := os.ReadDir(targetDir); err == nil && len(entries) > 0 {
			warning("%s is not empty: most initializers refuse to write into it", targetDir)
		}
	}

	newRepo := gitCfg.InitLocal && !gitCfg.HasExistingGit
	if newRepo && gitCfg.InitialCommit {
		dir := existingDir(targetDir)
		for _, key := range []string{"user.name", "user.email"} {
			if env.gitConfig(dir, key) == "" {
				blocking("git %s is not set: run git config --global %s <value>", key, key)
			}
		}
	}

	hasRepo := newRepo || gitCfg.HasExistingGit
	if hasRepo && gitCfg.CreatesGithubRepo() {
		if env.token() == "" {
			blocking("a GitHub token is required to create the repository: kapi config github.token <token>")
		} else if scopes, err := checkScopes(ctx, env); err != nil {
			warning("could not verify the GitHub token scopes: %v", err)
		} else if !scopes.Repo {
			blocking("the GitHub token is missing the repo scope needed to create repositories")
		}
	}
	if hasRepo && gitCfg.CreatesGitlabRepo() {
		if tok := env.gitlabToken(); tok == "" {
			blocking("a GitLab token is required to create the project: kapi config gitlab.token <token>")
		} else {
			ctx, cancel := context.WithTimeout(ctx, scopeCheckTimeout)
			scopes, err := env.gitlabScopes(ctx, tok)
			cancel()
			switch {
			case err != nil:
				warning("could not verify the GitLab token scopes: %v", err)
			case !slices.Contains(scopes, "api"):
				// NOTE: a warning, not a block: the GitLab docs do not name
				// the scope project creation needs, api is the known one.
				warning("the GitLab token has no api scope: creating the project will likely fail")
			}
		}
	}

	return issues
}

// checkRuntime reports an installed PHP or Node too old (or too new) for the
// framework. Lookup failures are silent: the check is a convenience, the
// initializer reports the same problem anyway, only later.
func checkRuntime(ctx context.Context, env preflightEnv, fw registry.Framework, pm packagemanager.PM) (Issue, bool) {
	if env.runtime == nil || env.localVersion == nil {
		return Issue{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, scopeCheckTimeout)
	defer cancel()
	tool, constraint, err := env.runtime(ctx, fw, pm)
	if err != nil || tool == "" || constraint == "" {
		return Issue{}, false
	}
	if _, err := env.lookPath(tool); err != nil {
		return Issue{}, false // NOTE: already reported as not installed.
	}
	installed := env.localVersion(tool)
	match, ok := semver.Satisfies(installed, constraint, tool == "php")
	if !ok || match {
		return Issue{}, false
	}
	return Issue{Blocking: true, Message: fmt.Sprintf("%s %s is installed, %s needs %s %s", tool, strings.TrimPrefix(installed, "v"), strings.TrimSpace(fw.Name+" "+fw.Version), tool, constraint)}, true
}

// InstallPreflight checks the tools needed to add packages to an existing
// project.
func InstallPreflight(fw registry.Framework, pm packagemanager.PM) []Issue {
	return installPreflight(defaultPreflightEnv, fw, pm)
}

func installPreflight(env preflightEnv, fw registry.Framework, pm packagemanager.PM) []Issue {
	tools := []string{"php", "composer"}
	if fw.Ecosystem == "js" {
		if pm == packagemanager.None {
			pm = packagemanager.NPM
		}
		tools = []string{pm.InstallArgs()[0]}
		if pm != packagemanager.Bun {
			tools = append([]string{"node"}, tools...)
		}
	}

	var issues []Issue
	for _, tool := range tools {
		if _, err := env.lookPath(tool); err != nil {
			issues = append(issues, Issue{Blocking: true, Message: fmt.Sprintf("%s is not installed or not in PATH", tool)})
		}
	}
	return issues
}

// scopeCheckTimeout bounds the GitHub call so an offline machine does not
// keep the summary waiting. It is a variable so tests can shorten it.
var scopeCheckTimeout = 4 * time.Second

func checkScopes(ctx context.Context, env preflightEnv) (config.TokenScopes, error) {
	ctx, cancel := context.WithTimeout(ctx, scopeCheckTimeout)
	defer cancel()
	return env.scopes(ctx)
}

// requiredTools lists the executables the planned steps run.
func requiredTools(fw registry.Framework, gitCfg gitconfig.GitConfig, pm packagemanager.PM, withPackages bool) []string {
	tools := map[string]struct{}{}
	if fw.PackageManager != "" {
		pm = packagemanager.Parse(fw.PackageManager)
	}
	switch fw.Ecosystem {
	case "php":
		tools["php"] = struct{}{}
		tools["composer"] = struct{}{}
		switch fw.ID {
		case "symfony", "symfony-skeleton":
			tools["symfony"] = struct{}{}
		case "laravel-starter-kit":
			tools["laravel"] = struct{}{}
		}
	case "js":
		if pm == packagemanager.None {
			pm = packagemanager.NPM
		}
		// NOTE: npm, pnpm, Yarn and npx all run on Node; Bun ships its own runtime.
		if pm != packagemanager.Bun {
			tools["node"] = struct{}{}
		}
		if fw.ID == "tauri" {
			// NOTE: Tauri builds its Rust core with cargo.
			tools["cargo"] = struct{}{}
		}
		tools[pm.ExecArgs()[0]] = struct{}{}
		tools[pm.CreateArgs()[0]] = struct{}{}
		if withPackages {
			tools[pm.InstallArgs()[0]] = struct{}{}
		}
	}
	if gitCfg.InitLocal || gitCfg.HasExistingGit {
		tools["git"] = struct{}{}
	}

	list := make([]string, 0, len(tools))
	for tool := range tools {
		list = append(list, tool)
	}
	sort.Strings(list)
	return list
}

// existingDir returns dir or its closest existing parent, where git commands
// can run before the project directory is created.
func existingDir(dir string) string {
	for {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

// HasBlocking reports whether any issue prevents scaffolding.
func HasBlocking(issues []Issue) bool {
	for _, issue := range issues {
		if issue.Blocking {
			return true
		}
	}
	return false
}

// ExtrasPreflight checks what the extra files need. Nothing here blocks but
// a missing node for .nvmrc: the files are still written, with placeholders.
func ExtrasPreflight(targetDir string, fw registry.Framework, gitCfg gitconfig.GitConfig, pm packagemanager.PM, ex extras.Extras) []Issue {
	return extrasPreflight(defaultPreflightEnv, targetDir, fw, gitCfg, pm, ex)
}

func extrasPreflight(env preflightEnv, targetDir string, fw registry.Framework, gitCfg gitconfig.GitConfig, pm packagemanager.PM, ex extras.Extras) []Issue {
	var issues []Issue
	warning := func(msg string) { issues = append(issues, Issue{Message: msg}) }
	dir := existingDir(targetDir)

	// NOTE: npm, pnpm and Yarn already require node; only Bun does not.
	if ex.Nvmrc && fw.Ecosystem == "js" && pm == packagemanager.Bun {
		if _, err := env.lookPath("node"); err != nil {
			issues = append(issues, Issue{Blocking: true, Message: "node is not installed or not in PATH: needed to write .nvmrc"})
		}
	}
	if ex.License == extras.LICENSE_MIT && env.gitConfig(dir, "user.name") == "" {
		warning("git user.name is not set: the MIT license keeps its [fullname] placeholder")
	}
	if (ex.Security || ex.CodeOfConduct) && env.gitConfig(dir, "user.email") == "" {
		warning("git user.email is not set: SECURITY.md and CODE_OF_CONDUCT.md get no contact address")
	}
	if ex.Docker && !DockerSupported(fw.ID) {
		warning("no Dockerfile for " + fw.Name + ": it does not run as a server container")
	}
	gitlabHost := gitCfg.RemoteHost == "gitlab"
	if ex.Codeowners {
		switch {
		case gitlabHost && env.gitlabToken() == "":
			warning("no GitLab token to read your username: CODEOWNERS gets a placeholder")
		case !gitlabHost && env.token() == "":
			warning("no GitHub token to read your login: CODEOWNERS gets a placeholder")
		}
	}
	if gitlabHost && (ex.ReleasePlease || ex.Updates == extras.UPDATES_DEPENDABOT) {
		warning("release-please and Dependabot run on GitHub only: they do nothing on a GitLab remote")
	}
	return issues
}
