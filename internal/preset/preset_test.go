package preset

import (
	"reflect"
	"strings"
	"testing"

	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/gitconfig"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/packages"
)

func stubGit(t *testing.T, hasGit bool, url string) {
	t.Helper()
	orig := detectGit
	detectGit = func(string) (bool, string) { return hasGit, url }
	t.Cleanup(func() { detectGit = orig })
}

func TestValidName(t *testing.T) {
	tests := map[string]bool{
		"api-node": true, "next_15.x": true, "A1": true,
		"": false, "has space": false, "a/b": false, "é": false,
		"0123456789012345678901234567890123456789":  true,
		"01234567890123456789012345678901234567890": false,
	}
	for name, want := range tests {
		if got := ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestFromResolve_RoundTrip(t *testing.T) {
	stubGit(t, false, "")
	fw, err := Framework("nextjs")
	if err != nil {
		t.Fatal(err)
	}
	in := Selection{
		Framework: fw,
		Packages:  []packages.Package{{Name: "zod", PinnedVersion: "3.23.0", Description: "dropped"}, {Name: "clsx"}},
		Git: gitconfig.GitConfig{
			InitLocal: true, UniversalGitignore: true, InitialCommit: true,
			RemoteHost: "github", RemotePrivate: true, RemoteHTTPS: true, RepoName: "project-specific",
			Collab: true, CI: "github",
		},
		PM: packagemanager.PNPM,
	}

	p := From(in)
	want := config.Preset{
		Framework:      "nextjs",
		Packages:       []config.PresetPackage{{Name: "zod", Version: "3.23.0"}, {Name: "clsx"}},
		PackageManager: "pnpm",
		Git: config.PresetGit{
			Init: true, Gitignore: true, InitialCommit: true,
			Remote: REMOTE_GITHUB_PRIVATE, HTTPS: true, Collab: true, CI: "github",
		},
	}
	if !reflect.DeepEqual(p, want) {
		t.Fatalf("From() = %+v\nwant     %+v", p, want)
	}

	out, err := Resolve(p, "/tmp/app")
	if err != nil {
		t.Fatal(err)
	}
	wantGit := in.Git
	wantGit.RepoName = "" // defaults to the directory name
	if out.Framework.ID != "nextjs" || out.PM != packagemanager.PNPM || out.Git != wantGit {
		t.Errorf("Resolve() = %+v", out)
	}
	wantPkgs := []packages.Package{{Name: "zod", PinnedVersion: "3.23.0"}, {Name: "clsx"}}
	if !reflect.DeepEqual(out.Packages, wantPkgs) {
		t.Errorf("packages = %+v, want %+v", out.Packages, wantPkgs)
	}
}

func TestFrom_DropsExistingRemoteAndNoneCI(t *testing.T) {
	p := From(Selection{Git: gitconfig.GitConfig{
		InitLocal: true, RemoteURL: "git@github.com:me/app.git", RemoteHost: "github", CI: "none",
	}})
	if p.Git.Remote != "" || p.Git.CI != "" {
		t.Errorf("git = %+v, want no remote and no CI", p.Git)
	}
}

func TestFrom_PHPHasNoPackageManager(t *testing.T) {
	fw, err := Framework("laravel")
	if err != nil {
		t.Fatal(err)
	}
	if p := From(Selection{Framework: fw, PM: packagemanager.NPM}); p.PackageManager != "" {
		t.Errorf("PackageManager = %q, want empty for PHP", p.PackageManager)
	}
}

func TestResolve_Git(t *testing.T) {
	github := config.PresetGit{Init: true, InitialCommit: true, Remote: REMOTE_GITHUB_PUBLIC}
	tests := []struct {
		name    string
		git     config.PresetGit
		hasGit  bool
		url     string
		wantCfg gitconfig.GitConfig
	}{
		{
			name:    "new repo creates the GitHub repository",
			git:     github,
			wantCfg: gitconfig.GitConfig{InitLocal: true, InitialCommit: true, RemoteHost: "github"},
		},
		{
			name:    "existing origin is reused",
			git:     github,
			hasGit:  true,
			url:     "git@gitlab.com:me/app.git",
			wantCfg: gitconfig.GitConfig{InitLocal: true, InitialCommit: true, HasExistingGit: true, RemoteURL: "git@gitlab.com:me/app.git", RemoteHost: "gitlab", HasExistingRemote: true},
		},
		{
			name:    "existing repo without origin gets the remote",
			git:     github,
			hasGit:  true,
			wantCfg: gitconfig.GitConfig{InitLocal: true, InitialCommit: true, HasExistingGit: true, RemoteHost: "github"},
		},
		{
			name:    "new repo creates the GitLab project",
			git:     config.PresetGit{Init: true, Remote: REMOTE_GITLAB_PRIVATE, HTTPS: true},
			wantCfg: gitconfig.GitConfig{InitLocal: true, RemoteHost: "gitlab", RemotePrivate: true, RemoteHTTPS: true},
		},
		{
			name:    "unknown remote value is ignored",
			git:     config.PresetGit{Init: true, Remote: "bitbucket-private"},
			wantCfg: gitconfig.GitConfig{InitLocal: true},
		},
		{
			name:    "no repository, no remote",
			git:     config.PresetGit{Remote: REMOTE_GITHUB_PRIVATE},
			wantCfg: gitconfig.GitConfig{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubGit(t, tt.hasGit, tt.url)
			s, err := Resolve(config.Preset{Framework: "laravel", Git: tt.git}, "/tmp/app")
			if err != nil {
				t.Fatal(err)
			}
			if s.Git != tt.wantCfg {
				t.Errorf("git = %+v\nwant  %+v", s.Git, tt.wantCfg)
			}
		})
	}
}

func TestResolve_UnknownFramework(t *testing.T) {
	stubGit(t, false, "")
	if _, err := Resolve(config.Preset{Framework: "nope"}, "/tmp/app"); err == nil {
		t.Error("expected an error for an unknown framework")
	}
}

func TestSaveRemove(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := Save("bad name", config.Preset{}); err == nil {
		t.Error("expected an error for an invalid name")
	}
	if err := Save("api", config.Preset{Framework: "express"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil || cfg.Presets["api"].Framework != "express" {
		t.Fatalf("saved presets = %+v (err %v)", cfg.Presets, err)
	}
	if found, err := Remove("api"); err != nil || !found {
		t.Errorf("Remove(api) = %v, %v; want true, nil", found, err)
	}
	if found, _ := Remove("api"); found {
		t.Error("Remove of a missing preset reported found")
	}
}

func TestFrom_GitlabRemote(t *testing.T) {
	p := From(Selection{Git: gitconfig.GitConfig{InitLocal: true, RemoteHost: "gitlab", RemoteHTTPS: true}})
	if p.Git.Remote != REMOTE_GITLAB_PUBLIC || !p.Git.HTTPS {
		t.Errorf("git = %+v, want a public GitLab project over HTTPS", p.Git)
	}
}

func TestFromResolve_Extras(t *testing.T) {
	stubGit(t, false, "")
	fw, err := Framework("nextjs")
	if err != nil {
		t.Fatal(err)
	}
	ex := extras.Extras{License: extras.LICENSE_MIT, Updates: extras.UPDATES_RENOVATE, Security: true}
	p := From(Selection{Framework: fw, Extras: ex})
	s, err := Resolve(p, "/tmp/app")
	if err != nil || s.Extras != ex {
		t.Errorf("extras = %+v (err %v), want %+v", s.Extras, err, ex)
	}
	if summary, _ := Summary(p); !strings.Contains(summary, "MIT · Renovate · security") {
		t.Errorf("Summary() = %q, want the extras listed", summary)
	}
}

func TestFromResolve_Options(t *testing.T) {
	stubGit(t, false, "")
	fw, err := Framework("nextjs")
	if err != nil {
		t.Fatal(err)
	}
	if err := fw.Choose([]string{"src-dir"}); err != nil {
		t.Fatal(err)
	}
	s, err := Resolve(From(Selection{Framework: fw}), "/tmp/app")
	if err != nil || strings.Join(s.Framework.Chosen, ",") != "src-dir" {
		t.Errorf("chosen = %v (err %v), want src-dir", s.Framework.Chosen, err)
	}
	if _, err := Resolve(config.Preset{Framework: "nextjs", Options: []string{"gone"}}, "/tmp/app"); err == nil {
		t.Error("a preset with an option the framework lost must fail")
	}
}

func TestFromResolve_FrameworkVersion(t *testing.T) {
	stubGit(t, false, "")
	fw, err := Framework("laravel")
	if err != nil {
		t.Fatal(err)
	}
	fw.Version = "12"
	p := From(Selection{Framework: fw})
	s, err := Resolve(p, "/tmp/app")
	if err != nil || s.Framework.Version != "12" {
		t.Errorf("version = %q (err %v), want 12", s.Framework.Version, err)
	}
	if summary, _ := Summary(p); !strings.Contains(summary, "Laravel 12") {
		t.Errorf("Summary() = %q", summary)
	}
}
