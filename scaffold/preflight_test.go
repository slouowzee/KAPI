package scaffold

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/gitconfig"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/registry"
)

func fakePreflightEnv(installed []string, gitValues map[string]string, token string, scopes config.TokenScopes, scopesErr error) preflightEnv {
	return preflightEnv{
		lookPath: func(file string) (string, error) {
			for _, tool := range installed {
				if tool == file {
					return "/usr/bin/" + file, nil
				}
			}
			return "", errors.New("not found")
		},
		gitConfig: func(_, key string) string { return gitValues[key] },
		token:     func() string { return token },
		scopes:    func(context.Context) (config.TokenScopes, error) { return scopes, scopesErr },
	}
}

func withGitlab(env preflightEnv, token string, scopes []string, err error) preflightEnv {
	env.gitlabToken = func() string { return token }
	env.gitlabScopes = func(context.Context, string) ([]string, error) { return scopes, err }
	return env
}

func TestPreflight(t *testing.T) {
	identity := map[string]string{"user.name": "Me", "user.email": "me@example.com"}
	allTools := []string{"php", "composer", "symfony", "node", "npm", "npx", "pnpm", "git"}

	tests := []struct {
		name         string
		dir          string
		fw           registry.Framework
		gitCfg       gitconfig.GitConfig
		pm           packagemanager.PM
		withPackages bool
		env          preflightEnv
		wantBlocking []string
		wantWarnings []string
	}{
		{
			name: "everything available",
			fw:   jsfw("nextjs"),
			pm:   packagemanager.PNPM,
			env:  fakePreflightEnv(allTools, identity, "tok", config.TokenScopes{Repo: true}, nil),
		},
		{
			name:         "missing composer and symfony cli",
			fw:           registry.Framework{ID: "symfony", Ecosystem: "php"},
			env:          fakePreflightEnv(nil, identity, "", config.TokenScopes{}, nil),
			wantBlocking: []string{"php is not installed", "composer is not installed", "symfony is not installed"},
		},
		{
			name:         "missing package manager",
			fw:           jsfw("nextjs"),
			pm:           packagemanager.Bun,
			withPackages: true,
			env:          fakePreflightEnv([]string{"git"}, identity, "", config.TokenScopes{}, nil),
			wantBlocking: []string{"bun is not installed", "bunx is not installed"},
		},
		{
			name:         "npm without node",
			fw:           jsfw("nextjs"),
			pm:           packagemanager.NPM,
			env:          fakePreflightEnv([]string{"npm", "npx"}, identity, "", config.TokenScopes{}, nil),
			wantBlocking: []string{"node is not installed"},
		},
		{
			name: "uppercase js folder is staged, not blocked",
			dir:  "TP3",
			fw:   jsfw("nextjs"),
			pm:   packagemanager.NPM,
			env:  fakePreflightEnv(allTools, identity, "", config.TokenScopes{}, nil),
		},
		{
			name:         "initial commit without git identity",
			fw:           fw("laravel"),
			gitCfg:       gitconfig.GitConfig{InitLocal: true, InitialCommit: true},
			env:          fakePreflightEnv(allTools, map[string]string{}, "", config.TokenScopes{}, nil),
			wantBlocking: []string{"git user.name is not set", "git user.email is not set"},
		},
		{
			name:   "no identity needed without initial commit",
			fw:     fw("laravel"),
			gitCfg: gitconfig.GitConfig{InitLocal: true},
			env:    fakePreflightEnv(allTools, map[string]string{}, "", config.TokenScopes{}, nil),
		},
		{
			name:         "github remote without token",
			fw:           fw("laravel"),
			gitCfg:       gitconfig.GitConfig{InitLocal: true, InitialCommit: true, RemoteHost: "github"},
			env:          fakePreflightEnv(allTools, identity, "", config.TokenScopes{}, nil),
			wantBlocking: []string{"GitHub token is required"},
		},
		{
			name:         "github token without repo scope",
			fw:           fw("laravel"),
			gitCfg:       gitconfig.GitConfig{InitLocal: true, RemoteHost: "github"},
			env:          fakePreflightEnv(allTools, identity, "tok", config.TokenScopes{WriteGPGKey: true}, nil),
			wantBlocking: []string{"missing the repo scope"},
		},
		{
			name:         "unverifiable scopes only warn",
			fw:           fw("laravel"),
			gitCfg:       gitconfig.GitConfig{InitLocal: true, RemoteHost: "github"},
			env:          fakePreflightEnv(allTools, identity, "tok", config.TokenScopes{}, errors.New("offline")),
			wantWarnings: []string{"could not verify the GitHub token scopes"},
		},
		{
			name:         "gitlab remote without token",
			fw:           fw("laravel"),
			gitCfg:       gitconfig.GitConfig{InitLocal: true, RemoteHost: "gitlab"},
			env:          withGitlab(fakePreflightEnv(allTools, identity, "", config.TokenScopes{}, nil), "", nil, nil),
			wantBlocking: []string{"GitLab token is required"},
		},
		{
			name:   "gitlab token with api scope",
			fw:     fw("laravel"),
			gitCfg: gitconfig.GitConfig{InitLocal: true, RemoteHost: "gitlab"},
			env:    withGitlab(fakePreflightEnv(allTools, identity, "", config.TokenScopes{}, nil), "glpat", []string{"api"}, nil),
		},
		{
			name:         "gitlab token without api scope warns",
			fw:           fw("laravel"),
			gitCfg:       gitconfig.GitConfig{InitLocal: true, RemoteHost: "gitlab"},
			env:          withGitlab(fakePreflightEnv(allTools, identity, "", config.TokenScopes{}, nil), "glpat", []string{"read_api"}, nil),
			wantWarnings: []string{"no api scope"},
		},
		{
			name:         "unverifiable gitlab scopes warn",
			fw:           fw("laravel"),
			gitCfg:       gitconfig.GitConfig{InitLocal: true, RemoteHost: "gitlab"},
			env:          withGitlab(fakePreflightEnv(allTools, identity, "", config.TokenScopes{}, nil), "glpat", nil, errors.New("offline")),
			wantWarnings: []string{"could not verify the GitLab token scopes"},
		},
		{
			name:   "gitlab URL needs no gitlab token",
			fw:     fw("laravel"),
			gitCfg: gitconfig.GitConfig{InitLocal: true, RemoteHost: "gitlab", RemoteURL: "git@gitlab.com:me/app.git"},
			env:    fakePreflightEnv(allTools, identity, "", config.TokenScopes{}, nil),
		},
		{
			name:   "existing remote needs no token",
			fw:     fw("laravel"),
			gitCfg: gitconfig.GitConfig{HasExistingGit: true, HasExistingRemote: true, RemoteHost: "github"},
			env:    fakePreflightEnv(allTools, identity, "", config.TokenScopes{}, nil),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "app")
			if tt.dir != "" {
				dir = filepath.Join(t.TempDir(), tt.dir)
			}
			issues := preflight(context.Background(), tt.env, dir, tt.fw, tt.gitCfg, tt.pm, tt.withPackages)

			var blocking, warnings []string
			for _, issue := range issues {
				if issue.Blocking {
					blocking = append(blocking, issue.Message)
				} else {
					warnings = append(warnings, issue.Message)
				}
			}
			assertIssues(t, "blocking", blocking, tt.wantBlocking)
			assertIssues(t, "warning", warnings, tt.wantWarnings)
			if HasBlocking(issues) != (len(tt.wantBlocking) > 0) {
				t.Errorf("HasBlocking = %v, want %v", HasBlocking(issues), len(tt.wantBlocking) > 0)
			}
		})
	}
}

func TestPreflight_NonEmptyDirectoryWarns(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := fakePreflightEnv([]string{"php", "composer"}, nil, "", config.TokenScopes{}, nil)

	issues := preflight(context.Background(), env, dir, fw("laravel"), gitconfig.GitConfig{}, packagemanager.None, false)

	if len(issues) != 1 || issues[0].Blocking || !strings.Contains(issues[0].Message, "is not empty") {
		t.Errorf("issues = %+v, want a single non-empty directory warning", issues)
	}
}

func assertIssues(t *testing.T, kind string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s issues = %q, want %d matching %q", kind, got, len(want), want)
		return
	}
	for _, w := range want {
		found := false
		for _, g := range got {
			if strings.Contains(g, w) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s issues = %q, want one containing %q", kind, got, w)
		}
	}
}

func TestPreflight_ScopeCheckTimesOut(t *testing.T) {
	orig := scopeCheckTimeout
	scopeCheckTimeout = 50 * time.Millisecond
	t.Cleanup(func() { scopeCheckTimeout = orig })

	env := fakePreflightEnv([]string{"php", "composer", "git"}, map[string]string{"user.name": "Me", "user.email": "me@example.com"}, "tok", config.TokenScopes{}, nil)
	env.scopes = func(ctx context.Context) (config.TokenScopes, error) {
		<-ctx.Done() // simulates an unreachable GitHub API
		return config.TokenScopes{}, ctx.Err()
	}

	start := time.Now()
	issues := preflight(context.Background(), env, filepath.Join(t.TempDir(), "app"), fw("laravel"), gitconfig.GitConfig{InitLocal: true, InitialCommit: true, RemoteHost: "github"}, packagemanager.None, false)

	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("preflight took %v, want the scope check to give up quickly", elapsed)
	}
	if HasBlocking(issues) || len(issues) != 1 || !strings.Contains(issues[0].Message, "could not verify") {
		t.Errorf("issues = %+v, want a single non-blocking warning", issues)
	}
}

func TestInstallPreflight(t *testing.T) {
	tests := []struct {
		name      string
		fw        registry.Framework
		pm        packagemanager.PM
		installed []string
		want      []string
	}{
		{name: "composer project ready", fw: fw("laravel"), installed: []string{"php", "composer"}},
		{name: "composer missing", fw: fw("laravel"), installed: []string{"php"}, want: []string{"composer is not installed"}},
		{name: "pnpm missing", fw: jsfw("nextjs"), pm: packagemanager.PNPM, installed: []string{"node"}, want: []string{"pnpm is not installed"}},
		{name: "bun needs no node", fw: jsfw("nextjs"), pm: packagemanager.Bun, installed: []string{"bun"}},
		{name: "default npm needs node", fw: jsfw("nextjs"), installed: []string{"npm"}, want: []string{"node is not installed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := fakePreflightEnv(tt.installed, nil, "", config.TokenScopes{}, nil)
			var got []string
			for _, issue := range installPreflight(env, tt.fw, tt.pm) {
				got = append(got, issue.Message)
			}
			assertIssues(t, "blocking", got, tt.want)
		})
	}
}

func TestExtrasPreflight(t *testing.T) {
	identity := map[string]string{"user.name": "Me", "user.email": "me@example.com"}
	tests := []struct {
		name         string
		fw           registry.Framework
		pm           packagemanager.PM
		gitCfg       gitconfig.GitConfig
		ex           extras.Extras
		env          preflightEnv
		wantBlocking []string
		wantWarnings []string
	}{
		{
			name: "everything available",
			fw:   jsfw("nextjs"),
			pm:   packagemanager.Bun,
			ex:   extras.Extras{License: extras.LICENSE_MIT, Nvmrc: true, Security: true, Codeowners: true, ReleasePlease: true},
			env:  fakePreflightEnv([]string{"node"}, identity, "tok", config.TokenScopes{}, nil),
		},
		{
			name:         "bun project without node for .nvmrc",
			fw:           jsfw("nextjs"),
			pm:           packagemanager.Bun,
			ex:           extras.Extras{Nvmrc: true},
			env:          fakePreflightEnv(nil, identity, "", config.TokenScopes{}, nil),
			wantBlocking: []string{"needed to write .nvmrc"},
		},
		{
			name:         "missing identity and token",
			fw:           fw("laravel"),
			ex:           extras.Extras{License: extras.LICENSE_MIT, CodeOfConduct: true, Codeowners: true},
			env:          fakePreflightEnv(nil, map[string]string{}, "", config.TokenScopes{}, nil),
			wantWarnings: []string{"[fullname] placeholder", "no contact address", "no GitHub token"},
		},
		{
			name:         "docker for a desktop app",
			fw:           registry.Framework{ID: "electron", Name: "Electron", Ecosystem: "js"},
			pm:           packagemanager.NPM,
			ex:           extras.Extras{Docker: true},
			env:          fakePreflightEnv(nil, identity, "", config.TokenScopes{}, nil),
			wantWarnings: []string{"no Dockerfile for Electron"},
		},
		{
			name:         "gitlab remote",
			fw:           fw("laravel"),
			gitCfg:       gitconfig.GitConfig{InitLocal: true, RemoteHost: "gitlab"},
			ex:           extras.Extras{Codeowners: true, Updates: extras.UPDATES_DEPENDABOT},
			env:          withGitlab(fakePreflightEnv(nil, identity, "github-tok", config.TokenScopes{}, nil), "", nil, nil),
			wantWarnings: []string{"no GitLab token", "GitHub only"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			issues := extrasPreflight(tt.env, t.TempDir(), tt.fw, tt.gitCfg, tt.pm, tt.ex)
			var blocking, warnings []string
			for _, issue := range issues {
				if issue.Blocking {
					blocking = append(blocking, issue.Message)
				} else {
					warnings = append(warnings, issue.Message)
				}
			}
			assertIssues(t, "blocking", blocking, tt.wantBlocking)
			assertIssues(t, "warning", warnings, tt.wantWarnings)
		})
	}
}

func TestPreflight_StagingFolderTaken(t *testing.T) {
	parent := t.TempDir()
	if err := os.Mkdir(filepath.Join(parent, "my-app"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := fakePreflightEnv([]string{"node", "npm", "npx"}, nil, "", config.TokenScopes{}, nil)
	issues := preflight(context.Background(), env, filepath.Join(parent, "My App"), jsfw("nextjs"), gitconfig.GitConfig{}, packagemanager.NPM, false)
	if len(issues) != 1 || !issues[0].Blocking || !strings.Contains(issues[0].Message, "already exists") {
		t.Errorf("issues = %+v, want one blocking staging conflict", issues)
	}
}

func TestPreflight_Runtime(t *testing.T) {
	laravel := registry.Framework{ID: "laravel", Name: "Laravel", Ecosystem: "php", Version: "12"}
	tests := []struct {
		name       string
		installed  string
		constraint string
		lookupErr  error
		want       string
	}{
		{name: "too old blocks", installed: "8.1.29", constraint: "^8.2", want: "php 8.1.29 is installed, Laravel 12 needs php ^8.2"},
		{name: "supported passes", installed: "8.3.12", constraint: "^8.2"},
		{name: "unknown constraint syntax is skipped", installed: "8.1.0", constraint: "dev-main"},
		{name: "no requirement passes", installed: "8.1.0"},
		{name: "lookup failure is silent", installed: "8.1.0", constraint: "^8.2", lookupErr: errors.New("offline")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := fakePreflightEnv([]string{"php", "composer"}, nil, "", config.TokenScopes{}, nil)
			env.runtime = func(context.Context, registry.Framework, packagemanager.PM) (string, string, error) {
				return "php", tt.constraint, tt.lookupErr
			}
			env.localVersion = func(string) string { return tt.installed }
			issues := preflight(context.Background(), env, t.TempDir()+"/app", laravel, gitconfig.GitConfig{}, packagemanager.None, false)
			var got string
			for _, is := range issues {
				if strings.Contains(is.Message, "is installed") {
					if !is.Blocking {
						t.Error("a runtime mismatch must block")
					}
					got = is.Message
				}
			}
			if got != tt.want {
				t.Errorf("issue = %q, want %q", got, tt.want)
			}
		})
	}
}
