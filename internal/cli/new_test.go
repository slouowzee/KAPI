package cli

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/scaffold"
)

func TestSplitPackageSpec(t *testing.T) {
	tests := []struct{ spec, name, version string }{
		{"zod", "zod", ""},
		{"zod@3.23.0", "zod", "3.23.0"},
		{"@tanstack/query", "@tanstack/query", ""},
		{"@tanstack/query@5.0.0", "@tanstack/query", "5.0.0"},
		{"laravel/pint:^1.0", "laravel/pint", "^1.0"},
		{"laravel/pint@1.2", "laravel/pint", "1.2"},
	}
	for _, tt := range tests {
		name, version := splitPackageSpec(tt.spec)
		if name != tt.name || version != tt.version {
			t.Errorf("splitPackageSpec(%q) = (%q, %q), want (%q, %q)", tt.spec, name, version, tt.name, tt.version)
		}
	}
}

func TestParseNew(t *testing.T) {
	cfg := config.Config{
		PackageManager: "bun",
		Presets: map[string]config.Preset{
			"api": {
				Framework:      "express",
				PackageManager: "pnpm",
				Packages:       []config.PresetPackage{{Name: "zod"}},
				Git:            config.PresetGit{Init: true, InitialCommit: true, Remote: "github-private", CI: "github"},
			},
		},
		FreezeVersionPackages: map[string][]config.FreezeVersionPackage{
			"npm": {{Name: "zod", Version: "3.0.0"}, {Name: "clsx", Version: "2.0.0"}},
		},
	}
	dir := filepath.Join(t.TempDir(), "app")

	t.Run("preset with overrides", func(t *testing.T) {
		req, err := parseNew([]string{dir, "--preset", "api", "--pkg", "clsx,dayjs@1.11.0", "--ci", "none", "--repo-name", "my-repo", "-y"}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		s := req.sel
		if req.dir != dir || !req.yes || s.Framework.ID != "express" || s.PM != packagemanager.PNPM {
			t.Errorf("req = %+v", req)
		}
		got := []string{}
		for _, p := range s.Packages {
			got = append(got, p.Name+"@"+p.PinnedVersion)
		}
		if want := "zod@3.0.0 clsx@2.0.0 dayjs@1.11.0"; strings.Join(got, " ") != want {
			t.Errorf("packages = %v, want %s (frozen versions applied)", got, want)
		}
		if !s.Git.CreatesGithubRepo() || !s.Git.RemotePrivate || s.Git.RepoName != "my-repo" || s.Git.CI != "" {
			t.Errorf("git = %+v", s.Git)
		}
	})

	t.Run("flags only, directory last, default PM from config", func(t *testing.T) {
		req, err := parseNew([]string{"--framework", "nextjs", "--git", "--remote", "git@github.com:me/app.git", dir}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		g := req.sel.Git
		if req.sel.PM != packagemanager.Bun || req.yes {
			t.Errorf("pm = %v yes = %v", req.sel.PM, req.yes)
		}
		if !g.InitLocal || !g.InitialCommit || g.RemoteURL != "git@github.com:me/app.git" || g.RemoteHost != "github" || g.CreatesGithubRepo() {
			t.Errorf("git = %+v", g)
		}
	})

	t.Run("gitlab remote", func(t *testing.T) {
		req, err := parseNew([]string{dir, "--framework", "laravel", "--git", "--remote", "gitlab-public", "--repo-name", "site"}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if g := req.sel.Git; !g.CreatesGitlabRepo() || g.RemotePrivate || g.RepoName != "site" {
			t.Errorf("git = %+v, want a public GitLab project named site", g)
		}
	})

	t.Run("extras", func(t *testing.T) {
		req, err := parseNew([]string{dir, "--framework", "nextjs", "--license", "mit", "--updates", "renovate", "--extras", "readme,coc"}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if ex := req.sel.Extras; ex.License != "mit" || ex.Updates != "renovate" || !ex.Readme || !ex.CodeOfConduct || ex.Security {
			t.Errorf("extras = %+v", ex)
		}
	})

	t.Run("framework options", func(t *testing.T) {
		req, err := parseNew([]string{dir, "--framework", "nextjs", "--options", "src-dir, empty"}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(req.sel.Framework.OptionArgs(), " "); got != "--src-dir --empty" {
			t.Errorf("option args = %q", got)
		}
		if _, err := parseNew([]string{dir, "--framework", "nextjs", "--options", "nope"}, cfg); err == nil || !strings.Contains(err.Error(), "src-dir") {
			t.Errorf("an unknown option must fail and list the known ones, got %v", err)
		}
		if _, err := parseNew([]string{dir, "--framework", "laravel", "--options", "pest"}, cfg); err == nil {
			t.Error("a framework without options must reject them")
		}
	})

	t.Run("framework version", func(t *testing.T) {
		req, err := parseNew([]string{dir, "--framework", "symfony", "--framework-version", "7.4"}, cfg)
		if err != nil || req.sel.Framework.Version != "7.4" {
			t.Errorf("version = %q (err %v), want 7.4", req.sel.Framework.Version, err)
		}
		if _, err := parseNew([]string{dir, "--framework", "slim", "--framework-version", "4"}, cfg); err == nil {
			t.Error("a framework without releases must reject a version")
		}
	})

	t.Run("dry run", func(t *testing.T) {
		req, err := parseNew([]string{dir, "--framework", "laravel", "--dry-run"}, cfg)
		if err != nil || !req.dryRun {
			t.Errorf("dryRun = %v (err %v), want true", req.dryRun, err)
		}
	})

	t.Run("false turns a preset option off", func(t *testing.T) {
		req, err := parseNew([]string{dir, "--preset", "api", "--git=false"}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if g := req.sel.Git; g.InitLocal || g.RemoteHost != "" {
			t.Errorf("git = %+v, want no repository and no remote", g)
		}
	})

	t.Run("elysia always uses bun", func(t *testing.T) {
		req, err := parseNew([]string{dir, "--framework", "elysia", "--pm", "pnpm"}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if req.sel.PM != packagemanager.Bun {
			t.Errorf("pm = %v, want bun", req.sel.PM)
		}
	})

	t.Run("PHP has no package manager", func(t *testing.T) {
		req, err := parseNew([]string{dir, "--framework", "laravel", "--pm", "npm"}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if req.sel.PM != packagemanager.None {
			t.Errorf("pm = %v, want none", req.sel.PM)
		}
	})

	errorCases := map[string][]string{
		"no directory":         {"--framework", "nextjs"},
		"two directories":      {dir, "other", "--framework", "nextjs"},
		"no framework":         {dir},
		"unknown preset":       {dir, "--preset", "nope"},
		"unknown framework":    {dir, "--framework", "nope"},
		"unknown PM":           {dir, "--framework", "nextjs", "--pm", "cargo"},
		"unknown CI":           {dir, "--framework", "nextjs", "--ci", "jenkins"},
		"unknown flag":         {dir, "--framework", "nextjs", "--nope"},
		"flag missing a value": {dir, "--framework"},
		"unknown license":      {dir, "--framework", "nextjs", "--license", "wtfpl"},
		"unknown update bot":   {dir, "--framework", "nextjs", "--updates", "greenkeeper"},
		"unknown extra":        {dir, "--framework", "nextjs", "--extras", "readme,nope"},
	}
	for name, args := range errorCases {
		t.Run(name, func(t *testing.T) {
			if _, err := parseNew(args, cfg); err == nil {
				t.Errorf("parseNew(%v) succeeded, want an error", args)
			}
		})
	}
}

func TestRunSteps(t *testing.T) {
	var ran []string
	step := func(label string, err error) scaffold.Step {
		return scaffold.Step{Label: label, Fn: func() error { ran = append(ran, label); return err }}
	}
	stream := scaffold.Step{Label: "stream", StreamFn: func(_ context.Context, onLine func(string)) error {
		ran = append(ran, "stream")
		onLine("hello from the tool")
		return nil
	}}

	var out strings.Builder
	err := runSteps(context.Background(), []scaffold.Step{step("a", nil), stream, step("b", errors.New("boom")), step("c", nil)}, &out)
	if err == nil || !strings.Contains(err.Error(), "b: boom") {
		t.Errorf("err = %v, want the failing step named", err)
	}
	if strings.Join(ran, ",") != "a,stream,b" {
		t.Errorf("ran = %v, want to stop at the failure", ran)
	}
	if !strings.Contains(out.String(), "hello from the tool") || strings.Contains(out.String(), "[4/4]") {
		t.Errorf("output = %q, want the streamed line and no step after the failure", out.String())
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ran = nil
	if err := runSteps(ctx, []scaffold.Step{step("a", nil), step("b", nil)}, &out); !errors.Is(err, context.Canceled) || len(ran) != 1 {
		t.Errorf("err = %v ran = %v, want to stop after the interrupted step", err, ran)
	}
}

func TestConfirm(t *testing.T) {
	tests := []struct {
		input   string
		want    bool
		wantErr bool
	}{
		{"y\n", true, false},
		{"YES\n", true, false},
		{"n\n", false, false},
		{"\n", false, false},
		{"y", true, false},
		{"", false, true},
	}
	for _, tt := range tests {
		got, err := confirm(strings.NewReader(tt.input))
		if got != tt.want || (err != nil) != tt.wantErr {
			t.Errorf("confirm(%q) = %v, %v; want %v, err %v", tt.input, got, err, tt.want, tt.wantErr)
		}
	}
}

func TestStepList(t *testing.T) {
	got := stepList([]scaffold.Step{{Label: "git init"}, {Label: "write LICENSE (MIT)"}})
	if !strings.Contains(got, " 1. git init") || !strings.Contains(got, " 2. write LICENSE (MIT)") {
		t.Errorf("stepList = %q", got)
	}
}
