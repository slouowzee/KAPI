package scaffold

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/gitconfig"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/packages"
	"github.com/slouowzee/kapi/internal/registry"
	"github.com/slouowzee/kapi/internal/testutil"
	"net/http"
	"net/http/httptest"
)

func TestRemoteSteps_GithubPrivate_UsesRepoName(t *testing.T) {
	cfg := gitconfig.GitConfig{
		RemoteHost:    "github",
		RemotePrivate: true,
		RepoName:      "my-awesome-repo",
	}
	steps := remoteSteps("/home/user/projects/myproject", cfg)

	if len(steps) == 0 {
		t.Fatal("expected steps for github remote, got none")
	}
	if !strings.Contains(steps[0].Label, "my-awesome-repo") {
		t.Errorf("first step label = %q, want to contain repo name 'my-awesome-repo'", steps[0].Label)
	}
}

func TestRemoteSteps_GithubPublic_UsesRepoName(t *testing.T) {
	cfg := gitconfig.GitConfig{
		RemoteHost:    "github",
		RemotePrivate: false,
		RepoName:      "public-lib",
	}
	steps := remoteSteps("/home/user/projects/myproject", cfg)

	if len(steps) == 0 {
		t.Fatal("expected steps for github remote, got none")
	}
	if !strings.Contains(steps[0].Label, "public-lib") {
		t.Errorf("first step label = %q, want to contain repo name 'public-lib'", steps[0].Label)
	}
}

func TestRemoteSteps_Github_FallsBackToDirBasename(t *testing.T) {
	cfg := gitconfig.GitConfig{
		RemoteHost:    "github",
		RemotePrivate: true,
		RepoName:      "",
	}
	steps := remoteSteps("/home/user/projects/myproject", cfg)

	if len(steps) == 0 {
		t.Fatal("expected steps for github remote, got none")
	}
	if !strings.Contains(steps[0].Label, "myproject") {
		t.Errorf("first step label = %q, want fallback dir basename 'myproject'", steps[0].Label)
	}
}

func TestRemoteSteps_Github_PrivateLabel(t *testing.T) {
	cfg := gitconfig.GitConfig{
		RemoteHost:    "github",
		RemotePrivate: true,
		RepoName:      "repo",
	}
	steps := remoteSteps("/tmp/proj", cfg)

	if !strings.Contains(steps[0].Label, "private") {
		t.Errorf("first step label = %q, want to contain 'private'", steps[0].Label)
	}
}

func TestRemoteSteps_Github_PublicLabel(t *testing.T) {
	cfg := gitconfig.GitConfig{
		RemoteHost:    "github",
		RemotePrivate: false,
		RepoName:      "repo",
	}
	steps := remoteSteps("/tmp/proj", cfg)

	if !strings.Contains(steps[0].Label, "public") {
		t.Errorf("first step label = %q, want to contain 'public'", steps[0].Label)
	}
}

func TestRemoteSteps_Github_ReturnsThreeSteps(t *testing.T) {
	cfg := gitconfig.GitConfig{RemoteHost: "github", RepoName: "repo", InitialCommit: true}
	steps := remoteSteps("/tmp/proj", cfg)

	if len(steps) != 3 {
		t.Errorf("expected 3 steps (create, remote add, push), got %d", len(steps))
	}
}

func TestRemoteSteps_ExistingURL_ReturnsTwoSteps(t *testing.T) {
	cfg := gitconfig.GitConfig{
		RemoteHost:    "custom",
		RemoteURL:     "git@mygit.internal:user/repo.git",
		InitialCommit: true,
	}
	steps := remoteSteps("/tmp/proj", cfg)

	if len(steps) != 2 {
		t.Errorf("expected 2 steps (remote add, push), got %d", len(steps))
	}
}

func TestRemoteSteps_ExistingURL_ContainsURL(t *testing.T) {
	const url = "git@mygit.internal:user/repo.git"
	cfg := gitconfig.GitConfig{RemoteHost: "custom", RemoteURL: url}
	steps := remoteSteps("/tmp/proj", cfg)

	if !strings.Contains(steps[0].Label, url) {
		t.Errorf("first step label = %q, want to contain URL %q", steps[0].Label, url)
	}
}

// A GitHub URL typed by the user must be added as origin, not turned into a
// brand-new repository.
func TestRemoteSteps_ExistingGithubURL_DoesNotCreateRepo(t *testing.T) {
	const url = "git@github.com:me/app.git"
	cfg := gitconfig.GitConfig{RemoteHost: "github", RemoteURL: url, InitialCommit: true}
	steps := remoteSteps("/tmp/proj", cfg)

	if hasLabel(steps, "create ") {
		t.Errorf("must not create a GitHub repo for an existing URL, got %v", stepLabels(steps))
	}
	if len(steps) != 2 || !strings.Contains(steps[0].Label, url) {
		t.Errorf("want [remote add %s, push], got %v", url, stepLabels(steps))
	}
}

func TestRemoteSteps_NoRemote_ReturnsNil(t *testing.T) {
	cfg := gitconfig.GitConfig{RemoteHost: "", RemoteURL: ""}
	steps := remoteSteps("/tmp/proj", cfg)

	if steps != nil {
		t.Errorf("expected nil steps when no remote configured, got %v", steps)
	}
}

func TestRemoteSteps_CustomHost_NoURL_ReturnsNil(t *testing.T) {
	cfg := gitconfig.GitConfig{RemoteHost: "custom", RemoteURL: ""}
	steps := remoteSteps("/tmp/proj", cfg)

	if steps != nil {
		t.Errorf("expected nil steps when RemoteURL is empty for custom host, got %v", steps)
	}
}

func TestWriteFileFn_CreatesFile(t *testing.T) {
	dir := t.TempDir()
	fn := writeFileFn(dir, "subdir/hello.txt", "hello world")

	if err := fn(); err != nil {
		t.Fatalf("writeFileFn returned error: %v", err)
	}

	content, err := os.ReadFile(filepath.Join(dir, "subdir", "hello.txt"))
	if err != nil {
		t.Fatalf("failed to read created file: %v", err)
	}
	if string(content) != "hello world" {
		t.Errorf("file content = %q, want 'hello world'", string(content))
	}
}

func TestWriteFileFn_CreatesNestedDirs(t *testing.T) {
	dir := t.TempDir()
	fn := writeFileFn(dir, "a/b/c/file.txt", "nested")

	if err := fn(); err != nil {
		t.Fatalf("writeFileFn returned error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "a", "b", "c", "file.txt")); err != nil {
		t.Errorf("expected nested file to be created: %v", err)
	}
}

func TestWriteFileFn_OverwritesExistingFile(t *testing.T) {
	dir := t.TempDir()

	fn1 := writeFileFn(dir, "file.txt", "first")
	if err := fn1(); err != nil {
		t.Fatal(err)
	}

	fn2 := writeFileFn(dir, "file.txt", "second")
	if err := fn2(); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(filepath.Join(dir, "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "second" {
		t.Errorf("file content after overwrite = %q, want 'second'", string(content))
	}
}

func fw(id string) registry.Framework { return registry.Framework{ID: id, Ecosystem: "php"} }

func TestGithubActionsCI_Laravel_HasEnvCopyAndKeyGenerate(t *testing.T) {
	out := githubActionsCI(fw("laravel"), packagemanager.NPM)
	if !strings.Contains(out, "cp .env.example .env") {
		t.Error("laravel CI should contain 'cp .env.example .env'")
	}
	if !strings.Contains(out, "php artisan key:generate") {
		t.Error("laravel CI should contain 'php artisan key:generate'")
	}
	if !strings.Contains(out, "composer test") {
		t.Error("laravel CI should contain 'composer test'")
	}
}

func TestGithubActionsCI_Symfony_NoEnvCopy(t *testing.T) {
	out := githubActionsCI(fw("symfony"), packagemanager.NPM)
	if strings.Contains(out, ".env.example") {
		t.Error("symfony CI must not reference .env.example")
	}
	if strings.Contains(out, "key:generate") {
		t.Error("symfony CI must not run key:generate")
	}
	if !strings.Contains(out, "php bin/phpunit") {
		t.Error("symfony CI should run 'php bin/phpunit'")
	}
	if !strings.Contains(out, "APP_ENV=test") {
		t.Error("symfony CI should set APP_ENV=test")
	}
}

func TestGithubActionsCI_ApiPlatform_NoEnvCopy(t *testing.T) {
	out := githubActionsCI(fw("api-platform"), packagemanager.NPM)
	if strings.Contains(out, ".env.example") {
		t.Error("api-platform CI must not reference .env.example")
	}
	if !strings.Contains(out, "php bin/phpunit") {
		t.Error("api-platform CI should run 'php bin/phpunit'")
	}
}

func TestGithubActionsCI_CodeIgniter_CopiesEnvFile(t *testing.T) {
	out := githubActionsCI(fw("codeigniter"), packagemanager.NPM)
	if strings.Contains(out, ".env.example") {
		t.Error("codeigniter CI must not reference .env.example")
	}
	if !strings.Contains(out, "cp env .env") {
		t.Error("codeigniter CI should contain 'cp env .env'")
	}
	if !strings.Contains(out, "composer test") {
		t.Error("codeigniter CI should run 'composer test'")
	}
}

func TestGithubActionsCI_WordPress_NoTestStep(t *testing.T) {
	out := githubActionsCI(fw("wordpress"), packagemanager.NPM)
	if strings.Contains(out, "composer test") {
		t.Error("wordpress CI should not contain 'composer test'")
	}
	if strings.Contains(out, ".env.example") {
		t.Error("wordpress CI must not reference .env.example")
	}
}

func TestGithubActionsCI_VanillaPhp_NoTestStep(t *testing.T) {
	out := githubActionsCI(fw("vanilla-php"), packagemanager.NPM)
	if strings.Contains(out, "composer test") {
		t.Error("vanilla-php CI should not contain 'composer test'")
	}
}

func TestGithubActionsCI_GenericPhp_ComposerTest(t *testing.T) {
	for _, id := range []string{"slim", "yii", "cakephp", "laminas", "drupal", "phalcon", "fuelphp", "leafphp"} {
		out := githubActionsCI(fw(id), packagemanager.NPM)
		if !strings.Contains(out, composerTestIfPresent) {
			t.Errorf("%s CI should only run 'composer test' when the script exists", id)
		}
		if gl := gitlabCI(fw(id), packagemanager.NPM); !strings.Contains(gl, composerTestIfPresent) {
			t.Errorf("%s gitlab CI should only run 'composer test' when the script exists", id)
		}
		if strings.Contains(out, ".env.example") {
			t.Errorf("%s CI must not reference .env.example", id)
		}
	}
}

func TestGitlabCI_Laravel_HasEnvCopyAndKeyGenerate(t *testing.T) {
	out := gitlabCI(fw("laravel"), packagemanager.NPM)
	if !strings.Contains(out, "cp .env.example .env") {
		t.Error("laravel gitlab CI should contain 'cp .env.example .env'")
	}
	if !strings.Contains(out, "php artisan key:generate") {
		t.Error("laravel gitlab CI should contain 'php artisan key:generate'")
	}
	if !strings.Contains(out, "composer test") {
		t.Error("laravel gitlab CI should run 'composer test'")
	}
}

func TestGitlabCI_Symfony_UsesBinPhpunit(t *testing.T) {
	out := gitlabCI(fw("symfony"), packagemanager.NPM)
	if strings.Contains(out, ".env.example") {
		t.Error("symfony gitlab CI must not reference .env.example")
	}
	if !strings.Contains(out, "php bin/phpunit") {
		t.Error("symfony gitlab CI should run 'php bin/phpunit'")
	}
}

func TestGitlabCI_CodeIgniter_CopiesEnvFile(t *testing.T) {
	out := gitlabCI(fw("codeigniter"), packagemanager.NPM)
	if !strings.Contains(out, "cp env .env") {
		t.Error("codeigniter gitlab CI should contain 'cp env .env'")
	}
}

func TestGitlabCI_WordPress_NoTestCommand(t *testing.T) {
	out := gitlabCI(fw("wordpress"), packagemanager.NPM)
	if strings.Contains(out, "composer test") {
		t.Error("wordpress gitlab CI should not run 'composer test'")
	}
}

func jsfw(id string) registry.Framework { return registry.Framework{ID: id, Ecosystem: "js"} }

func TestGithubActionsCI_JS_NPM_UsesIfPresentAfter(t *testing.T) {
	out := githubActionsCI(jsfw("nextjs"), packagemanager.NPM)
	if !strings.Contains(out, "npm run test --if-present") {
		t.Errorf("npm CI should contain 'npm run test --if-present', got:\n%s", out)
	}
	if !strings.Contains(out, "npm run build --if-present") {
		t.Errorf("npm CI should contain 'npm run build --if-present', got:\n%s", out)
	}
}

func TestGithubActionsCI_JS_PNPM_UsesIfPresentBefore(t *testing.T) {
	out := githubActionsCI(jsfw("nextjs"), packagemanager.PNPM)
	if !strings.Contains(out, "pnpm run --if-present test") {
		t.Errorf("pnpm CI should contain 'pnpm run --if-present test', got:\n%s", out)
	}
	if strings.Contains(out, "pnpm run test --if-present") {
		t.Errorf("pnpm CI must not put --if-present after script name, got:\n%s", out)
	}
}

func TestGithubActionsCI_JS_Yarn_GuardsMissingScripts(t *testing.T) {
	out := githubActionsCI(jsfw("nuxt"), packagemanager.Yarn)
	if !strings.Contains(out, "then yarn run test; fi") {
		t.Errorf("yarn CI should only run the test script when it exists, got:\n%s", out)
	}
	if strings.Contains(out, "--if-present") {
		t.Errorf("yarn does not support --if-present, got:\n%s", out)
	}
}

func TestGithubActionsCI_JS_Bun_UsesIfPresentBefore(t *testing.T) {
	out := githubActionsCI(jsfw("sveltekit"), packagemanager.Bun)
	if !strings.Contains(out, "npm run test --if-present") {
		t.Errorf("bun CI should fallback to npm run test --if-present, got:\n%s", out)
	}
}

func TestGitlabCI_JS_PNPM_UsesIfPresentBefore(t *testing.T) {
	out := gitlabCI(jsfw("express"), packagemanager.PNPM)
	if !strings.Contains(out, "pnpm run --if-present test") {
		t.Errorf("pnpm gitlab CI should contain 'pnpm run --if-present test', got:\n%s", out)
	}
}

func TestRemoteSteps_ExistingRemote_ReturnsNil(t *testing.T) {
	tests := []struct {
		name string
		cfg  gitconfig.GitConfig
	}{
		{name: "github origin", cfg: gitconfig.GitConfig{HasExistingGit: true, HasExistingRemote: true, RemoteHost: "github", RemoteURL: "git@github.com:me/app.git"}},
		{name: "gitlab origin", cfg: gitconfig.GitConfig{HasExistingGit: true, HasExistingRemote: true, RemoteHost: "gitlab", RemoteURL: "git@gitlab.com:me/app.git"}},
		{name: "custom origin", cfg: gitconfig.GitConfig{HasExistingGit: true, HasExistingRemote: true, RemoteHost: "custom", RemoteURL: "git@mygit.internal:me/app.git"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if steps := remoteSteps("/tmp/proj", tt.cfg); steps != nil {
				t.Errorf("expected no remote steps for an existing origin, got %d", len(steps))
			}
		})
	}
}

func stepLabels(steps []Step) []string {
	labels := make([]string, len(steps))
	for i, s := range steps {
		labels[i] = s.Label
	}
	return labels
}

func hasLabel(steps []Step, prefix string) bool {
	for _, l := range stepLabels(steps) {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}

func TestPlan_GitSteps(t *testing.T) {
	tests := []struct {
		name      string
		cfg       gitconfig.GitConfig
		wantInit  bool
		wantDev   bool
		wantPush  bool
		wantRepo  bool
		wantFiles bool
	}{
		{
			name:     "init without initial commit",
			cfg:      gitconfig.GitConfig{InitLocal: true, RemoteHost: "custom", RemoteURL: "git@host:me/app.git"},
			wantInit: true, wantRepo: false, wantPush: false,
		},
		{
			name:     "init with initial commit pushes",
			cfg:      gitconfig.GitConfig{InitLocal: true, InitialCommit: true, RemoteHost: "custom", RemoteURL: "git@host:me/app.git"},
			wantInit: true, wantPush: true,
		},
		{
			name:      "no repo skips remote and dev branch",
			cfg:       gitconfig.GitConfig{Collab: true, RemoteHost: "github", RepoName: "app"},
			wantFiles: true,
		},
		{
			name:      "collab with repo creates dev branch",
			cfg:       gitconfig.GitConfig{InitLocal: true, InitialCommit: true, Collab: true},
			wantInit:  true,
			wantDev:   true,
			wantFiles: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			steps := Plan("/tmp/x/app", fw("laravel"), nil, tt.cfg, packagemanager.None, extras.Extras{})
			if got := hasLabel(steps, "git init"); got != tt.wantInit {
				t.Errorf("git init present = %v, want %v (%v)", got, tt.wantInit, stepLabels(steps))
			}
			if got := hasLabel(steps, "create dev branch"); got != tt.wantDev {
				t.Errorf("dev branch present = %v, want %v (%v)", got, tt.wantDev, stepLabels(steps))
			}
			if got := hasLabel(steps, "git push"); got != tt.wantPush {
				t.Errorf("push present = %v, want %v (%v)", got, tt.wantPush, stepLabels(steps))
			}
			if got := hasLabel(steps, "create public GitHub repo") || hasLabel(steps, "create private GitHub repo"); got != tt.wantRepo {
				t.Errorf("github repo creation present = %v, want %v (%v)", got, tt.wantRepo, stepLabels(steps))
			}
			if got := hasLabel(steps, "write CONTRIBUTING.md"); got != tt.wantFiles {
				t.Errorf("collab files present = %v, want %v (%v)", got, tt.wantFiles, stepLabels(steps))
			}
		})
	}
}

func indexOfLabel(steps []Step, prefix string) int {
	for i, l := range stepLabels(steps) {
		if strings.HasPrefix(l, prefix) {
			return i
		}
	}
	return -1
}

func TestPlan_CollabAndCIAreCommittedBeforePush(t *testing.T) {
	cfg := gitconfig.GitConfig{
		InitLocal:     true,
		InitialCommit: true,
		Collab:        true,
		CI:            "github",
		RemoteHost:    "custom",
		RemoteURL:     "git@host:me/app.git",
	}
	steps := Plan("/tmp/x/app", fw("laravel"), nil, cfg, packagemanager.None, extras.Extras{})

	commit := indexOfLabel(steps, "git add -A")
	order := []struct {
		label  string
		before bool
	}{
		{label: "write CONTRIBUTING.md", before: true},
		{label: "write .github/workflows/ci.yml", before: true},
		{label: "git push -u origin HEAD", before: false},
		{label: "create dev branch", before: false},
		{label: "git push -u origin dev", before: false},
	}
	for _, o := range order {
		idx := indexOfLabel(steps, o.label)
		if idx == -1 {
			t.Errorf("missing step %q in %v", o.label, stepLabels(steps))
			continue
		}
		if (idx < commit) != o.before {
			t.Errorf("step %q at %d, initial commit at %d (before=%v)", o.label, idx, commit, o.before)
		}
	}
	if indexOfLabel(steps, "git push -u origin HEAD") > indexOfLabel(steps, "create dev branch") {
		t.Error("default branch must be pushed before dev is created")
	}
}

func TestPlan_CollabWithoutRemote_NoDevPush(t *testing.T) {
	cfg := gitconfig.GitConfig{InitLocal: true, InitialCommit: true, Collab: true}
	steps := Plan("/tmp/x/app", fw("laravel"), nil, cfg, packagemanager.None, extras.Extras{})

	if indexOfLabel(steps, "git push") != -1 {
		t.Errorf("no push expected without remote, got %v", stepLabels(steps))
	}
}

func TestDevBranchStep_KeepsExistingBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("commit", "-q", "--allow-empty", "-m", "init")
	run("branch", "dev")

	for i := 0; i < 2; i++ {
		if err := devBranchStep(dir).Fn(); err != nil {
			t.Fatalf("devBranchStep run %d: %v", i, err)
		}
	}
}

func TestMergeGitignoreFn(t *testing.T) {
	const universal = "# Env\n.env\n.env.*\n\nnode_modules/\n"

	tests := []struct {
		name     string
		existing *string
		want     []string
		wantNot  []string
	}{
		{
			name: "no existing file writes universal",
			want: []string{"# Env", ".env", "node_modules/"},
		},
		{
			name:     "keeps framework rules and appends missing ones",
			existing: ptr("/storage/*.key\n.env\n"),
			want:     []string{"/storage/*.key", ".env", ".env.*", "node_modules/", "# Added by kapi"},
		},
		{
			name:     "nothing missing leaves file untouched",
			existing: ptr(".env\n.env.*\nnode_modules/"),
			wantNot:  []string{"# Added by kapi"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, ".gitignore")
			if tt.existing != nil {
				if err := os.WriteFile(path, []byte(*tt.existing), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			if err := mergeGitignoreFn(dir, universal)(); err != nil {
				t.Fatalf("mergeGitignoreFn: %v", err)
			}

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(string(data), "\n")
			count := func(rule string) int {
				n := 0
				for _, l := range lines {
					if l == rule {
						n++
					}
				}
				return n
			}
			for _, w := range tt.want {
				if count(w) != 1 {
					t.Errorf("rule %q appears %d times, want exactly once:\n%s", w, count(w), data)
				}
			}
			for _, w := range tt.wantNot {
				if count(w) != 0 {
					t.Errorf("rule %q should not be present:\n%s", w, data)
				}
			}
		})
	}
}

func ptr(s string) *string { return &s }

func TestFrameworkSteps_JSInitializers(t *testing.T) {
	tests := []struct {
		id              string
		pm              packagemanager.PM
		wantLabel       string
		wantInteractive bool
	}{
		{id: "astro", pm: packagemanager.NPM, wantLabel: "npm create astro@latest app", wantInteractive: true},
		{id: "astro", pm: packagemanager.Bun, wantLabel: "bun create astro@latest app", wantInteractive: true},
		{id: "hono", pm: packagemanager.NPM, wantLabel: "npm create hono@latest app", wantInteractive: true},
		{id: "hono", pm: packagemanager.PNPM, wantLabel: "pnpm create hono@latest app", wantInteractive: true},
		{id: "react-router", pm: packagemanager.NPM, wantLabel: "npm create react-router@latest app", wantInteractive: true},
		{id: "tauri", pm: packagemanager.Bun, wantLabel: "bun create tauri-app@latest app", wantInteractive: true},
		{id: "electron", pm: packagemanager.NPM, wantLabel: "npx create-electron-app@latest app --template=vite-typescript", wantInteractive: true},
	}
	for _, tt := range tests {
		t.Run(tt.id+"/"+tt.pm.String(), func(t *testing.T) {
			steps := frameworkSteps("/tmp/x/app", jsfw(tt.id), tt.pm)
			if len(steps) != 1 {
				t.Fatalf("expected 1 step, got %d", len(steps))
			}
			if steps[0].Label != tt.wantLabel {
				t.Errorf("label = %q, want %q", steps[0].Label, tt.wantLabel)
			}
			if (steps[0].Cmd != nil) != tt.wantInteractive {
				t.Errorf("interactive = %v, want %v", steps[0].Cmd != nil, tt.wantInteractive)
			}
		})
	}
}

func TestFrameworkSteps_ViteTemplateFlags(t *testing.T) {
	tests := []struct {
		pm   packagemanager.PM
		want string
	}{
		{pm: packagemanager.NPM, want: "npm create vite@latest app -- --template vue-ts --no-interactive"},
		{pm: packagemanager.PNPM, want: "pnpm create vite@latest app --template vue-ts --no-interactive"},
		{pm: packagemanager.Yarn, want: "yarn create vite@latest app --template vue-ts --no-interactive"},
		{pm: packagemanager.Bun, want: "bun create vite@latest app --template vue-ts --no-interactive"},
	}
	for _, tt := range tests {
		t.Run(tt.pm.String(), func(t *testing.T) {
			steps := frameworkSteps("/tmp/x/app", jsfw("vue-vite"), tt.pm)
			if steps[0].Label != tt.want {
				t.Errorf("label = %q, want %q", steps[0].Label, tt.want)
			}
		})
	}
}

func TestPlan_JSWithoutPackageManager_DefaultsToNpm(t *testing.T) {
	steps := Plan("/tmp/x/app", jsfw("nestjs"), nil, gitconfig.GitConfig{}, packagemanager.None, extras.Extras{})
	if want := "npx @nestjs/cli@latest new app --package-manager npm"; steps[0].Label != want {
		t.Errorf("label = %q, want %q", steps[0].Label, want)
	}
}

func TestStreamCmd_CancelStopsChildProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups are unix only")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- streamCmd("", "sh", "-c", "sleep 30 & sleep 30; wait")(ctx, func(string) {})
	}()

	time.Sleep(200 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Error("expected an error for a cancelled command")
		}
	case <-time.After(abortGracePeriod + 3*time.Second):
		t.Fatal("command did not stop after cancellation")
	}
}

func TestMkdirSteps_CreateDirectoriesNatively(t *testing.T) {
	tests := []struct {
		name string
		fw   registry.Framework
	}{
		{name: "unknown framework", fw: registry.Framework{ID: "unknown", Ecosystem: "js"}},
		{name: "vanilla php", fw: fw("vanilla-php")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "nested", "app")
			step := frameworkSteps(dir, tt.fw, packagemanager.NPM)[0]
			if step.Fn == nil || step.StreamFn != nil || step.Cmd != nil {
				t.Fatal("mkdir must run in-process, not through an external command")
			}
			if err := step.Fn(); err != nil {
				t.Fatalf("mkdir step: %v", err)
			}
			if info, err := os.Stat(dir); err != nil || !info.IsDir() {
				t.Errorf("directory %s was not created", dir)
			}
		})
	}
}

func TestStreamCmd_VeryLongLineDoesNotBlock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a unix shell")
	}
	script := "head -c 3000000 /dev/zero | tr '\\0' a; echo; head -c 3000000 /dev/zero | tr '\\0' b; echo; echo done"
	done := make(chan error, 1)
	var lines []string
	go func() {
		done <- streamCmd("", "sh", "-c", script)(context.Background(), func(l string) {
			if len(l) < 200 {
				lines = append(lines, l)
			}
		})
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("command failed: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("streaming blocked on a very long output line")
	}
	if !slices.Contains(lines, lineTooLongNotice) || lines[len(lines)-1] != "done" {
		t.Errorf("expected a notice per long line and the following output, got %v", lines)
	}
}

func TestStreamCmd_OrphanHoldingOutputDoesNotBlock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a unix shell")
	}
	orig := abortGracePeriod
	abortGracePeriod = 300 * time.Millisecond
	t.Cleanup(func() { abortGracePeriod = orig })

	done := make(chan error, 1)
	var lines []string
	go func() {
		// The background sleep inherits stdout and outlives the shell.
		done <- streamCmd("", "sh", "-c", "sleep 3 & echo hello")(context.Background(), func(l string) {
			lines = append(lines, l)
		})
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("a successful command must not fail because of an orphan: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("streaming blocked on output kept open by an orphaned process")
	}
	if !slices.Equal(lines, []string{"hello"}) {
		t.Errorf("lines = %v, want [hello]", lines)
	}
}

func TestLineWriter(t *testing.T) {
	tests := []struct {
		name   string
		writes []string
		want   []string
	}{
		{name: "split across writes", writes: []string{"hel", "lo\nwor", "ld\n"}, want: []string{"hello", "world"}},
		{name: "unterminated last line is flushed", writes: []string{"a\nb"}, want: []string{"a", "b"}},
		{name: "long line is replaced by a notice", writes: []string{"0123456789ABC\nok\n"}, want: []string{lineTooLongNotice, "ok"}},
		{name: "long line across writes", writes: []string{"0123456789", "ABCDEF", "GH\nok"}, want: []string{lineTooLongNotice, "ok"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			w := &lineWriter{onLine: func(l string) { got = append(got, l) }, maxLine: 10}
			for _, s := range tt.writes {
				if n, err := w.Write([]byte(s)); err != nil || n != len(s) {
					t.Fatalf("Write(%q) = %d, %v", s, n, err)
				}
			}
			w.flush()
			if _, err := w.Write([]byte("late\n")); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("lines = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestInstallPlan(t *testing.T) {
	pint := []packages.Package{{Name: "laravel/pint"}}
	tests := []struct {
		name    string
		fw      registry.Framework
		pm      packagemanager.PM
		install []packages.Package
		remove  []packages.Package
		want    []string
	}{
		{name: "composer project", fw: fw("vanilla-php"), install: pint, want: []string{"composer require laravel/pint"}},
		{name: "js without pm uses npm", fw: jsfw("vanilla-vite"), install: pint, want: []string{"npm install laravel/pint"}},
		{name: "js with detected pm", fw: jsfw("vanilla-vite"), pm: packagemanager.Bun, install: pint, want: []string{"bun add laravel/pint"}},
		{name: "nothing to do", fw: jsfw("vanilla-vite"), pm: packagemanager.NPM, want: nil},
		{
			name: "js removals first then installs split by dev", fw: jsfw("vanilla-vite"), pm: packagemanager.PNPM,
			install: []packages.Package{{Name: "zod"}, {Name: "vitest", PinnedVersion: "3.0.0", Dev: true}, {Name: "react", PinnedVersion: "19.0.0"}},
			remove:  []packages.Package{{Name: "lodash"}, {Name: "eslint", Dev: true}},
			want: []string{
				"pnpm remove lodash eslint",
				"pnpm add zod react@19.0.0",
				"pnpm add -D vitest@3.0.0",
				"  • react pinned to 19.0.0",
				"  • vitest pinned to 3.0.0",
			},
		},
		{
			name: "composer removals and dev requires", fw: fw("laravel"),
			install: []packages.Package{{Name: "pestphp/pest", PinnedVersion: "^3.0", Dev: true}},
			remove:  []packages.Package{{Name: "laravel/sanctum"}, {Name: "phpunit/phpunit", Dev: true}},
			want: []string{
				"composer remove laravel/sanctum",
				"composer remove --dev phpunit/phpunit",
				"composer require --dev pestphp/pest:^3.0",
				"  • pestphp/pest pinned to ^3.0",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			steps := InstallPlan("/tmp/app", tt.fw, tt.install, tt.remove, tt.pm)
			if got := stepLabels(steps); !slices.Equal(got, tt.want) {
				t.Errorf("steps = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStopRunningCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a unix shell")
	}
	done := make(chan error, 1)
	started := make(chan struct{})
	go func() {
		// "started" is printed once both sleeps belong to the process group.
		script := "sleep 30 & sleep 30 & echo started; wait"
		done <- streamCmd("", "sh", "-c", script)(context.Background(), func(line string) {
			if line == "started" {
				close(started)
			}
		})
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("command did not start")
	}
	StopRunningCommands()

	select {
	case err := <-done:
		if err == nil {
			t.Error("expected an error for a terminated command")
		}
	case <-time.After(abortGracePeriod + 3*time.Second):
		t.Fatal("command kept running after StopRunningCommands")
	}

	running.mu.Lock()
	defer running.mu.Unlock()
	if len(running.procs) != 0 {
		t.Errorf("%d commands still tracked after they exited", len(running.procs))
	}
}

func TestFrameworkSteps_PHPProjectSkeletons(t *testing.T) {
	// phalcon/phalcon and leafs/leaf are libraries, not composer create-project
	// starters; they must not appear as the scaffolded package.
	tests := []struct {
		id        string
		wantLabel string
	}{
		{id: "phalcon", wantLabel: "composer create-project phalcon/invo app"},
		{id: "leafphp", wantLabel: "composer create-project leafs/mvc app"},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			steps := frameworkSteps("/tmp/x/app", fw(tt.id), packagemanager.None)
			if len(steps) != 1 || steps[0].Label != tt.wantLabel {
				t.Errorf("steps = %v, want [%q]", stepLabels(steps), tt.wantLabel)
			}
		})
	}
}

func TestFrameworkSteps_ApiPlatform_UsesSymfonySkeletonAndPack(t *testing.T) {
	// api-platform/api-platform is abandoned in favor of api-platform/api-pack,
	// which is a Symfony Flex pack meant to be required into a skeleton, not
	// created standalone.
	steps := frameworkSteps("/tmp/x/app", fw("api-platform"), packagemanager.None)
	want := []string{
		"composer create-project symfony/skeleton app",
		"composer require api-platform/api-pack",
	}
	if !slices.Equal(stepLabels(steps), want) {
		t.Errorf("steps = %v, want %v", stepLabels(steps), want)
	}
}

func TestRemoteSteps_Gitlab(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GITLAB_TOKEN", "glpat-test")
	var gotPath, gotToken string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotToken = r.URL.Path, r.Header.Get("PRIVATE-TOKEN")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ssh_url_to_repo":"git@gitlab.com:me/repo.git","http_url_to_repo":"https://gitlab.com/me/repo.git"}`))
	}))
	defer ts.Close()
	orig := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = orig })
	http.DefaultTransport = testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		req2 := req.Clone(req.Context())
		req2.URL.Scheme, req2.URL.Host = "http", ts.Listener.Addr().String()
		return orig.RoundTrip(req2)
	})

	cfg := gitconfig.GitConfig{InitLocal: true, RemoteHost: "gitlab", RemotePrivate: true, RepoName: "repo", InitialCommit: true}
	steps := remoteSteps("/tmp/proj", cfg)
	if len(steps) != 3 || steps[0].Label != "create private GitLab repo: repo" || steps[1].Label != "git remote add origin <gitlab url>" {
		t.Fatalf("steps = %v", stepLabels(steps))
	}
	if err := steps[0].Fn(); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v4/projects" || gotToken != "glpat-test" {
		t.Errorf("GitLab API called at %q with token %q", gotPath, gotToken)
	}
}

func TestFrameworkSteps_EveryRegistryFrameworkIsHandled(t *testing.T) {
	frameworks, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range frameworks {
		if f.ID == "vanilla-php" {
			continue // NOTE: creating the directory is its first real step.
		}
		steps := frameworkSteps("/tmp/x/app", f, packagemanager.NPM)
		if len(steps) == 0 || strings.HasPrefix(steps[0].Label, "mkdir") {
			t.Errorf("framework %q falls back to an empty directory: add it to frameworkSteps", f.ID)
		}
	}
}

func TestPlan_ElysiaAlwaysUsesBun(t *testing.T) {
	elysia := registry.Framework{ID: "elysia", Ecosystem: "js", PackageManager: "bun"}
	steps := Plan("/tmp/x/app", elysia, []packages.Package{{Name: "zod"}}, gitconfig.GitConfig{}, packagemanager.NPM, extras.Extras{})
	labels := stepLabels(steps)
	if len(labels) != 2 || labels[0] != "bun create elysia app" || !strings.HasPrefix(labels[1], "bun add") {
		t.Errorf("labels = %v, want the Bun initializer and install", labels)
	}
	tools := requiredTools(elysia, gitconfig.GitConfig{}, packagemanager.NPM, true)
	if strings.Join(tools, ",") != "bun,bunx" {
		t.Errorf("tools = %v, want Bun only", tools)
	}
}

func TestFrameworkSteps_NewToolRequirements(t *testing.T) {
	kit := registry.Framework{ID: "laravel-starter-kit", Ecosystem: "php"}
	steps := frameworkSteps("/tmp/x/app", kit, packagemanager.None)
	if len(steps) != 1 || steps[0].Label != "laravel new app" || steps[0].Cmd == nil {
		t.Errorf("steps = %v, want the interactive Laravel installer", stepLabels(steps))
	}
	if tools := strings.Join(requiredTools(kit, gitconfig.GitConfig{}, packagemanager.None, false), ","); tools != "composer,laravel,php" {
		t.Errorf("starter kit tools = %s", tools)
	}
	if tools := strings.Join(requiredTools(jsfw("tauri"), gitconfig.GitConfig{}, packagemanager.NPM, false), ","); !strings.Contains(tools, "cargo") {
		t.Errorf("tauri tools = %s, want cargo", tools)
	}
}

func TestQwikSteps(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-site")
	steps := frameworkSteps(dir, jsfw("qwik"), packagemanager.PNPM)
	want := []string{"pnpm create qwik@latest empty my-site", "rename the package to my-site", "pnpm install"}
	if strings.Join(stepLabels(steps), "|") != strings.Join(want, "|") {
		t.Fatalf("labels = %v, want %v", stepLabels(steps), want)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := "{\n  \"name\": \"my-qwik-empty-starter\",\n  \"private\": true\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := steps[1].Fn(); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "package.json"))
	if string(got) != "{\n  \"name\": \"my-site\",\n  \"private\": true\n}\n" {
		t.Errorf("package.json = %s", got)
	}
}

func TestCIGithubStep_ActionVersionsAndPnpmPin(t *testing.T) {
	tests := []struct {
		name        string
		packageJSON string
		wantVersion bool
	}{
		{name: "no packageManager keeps version latest", packageJSON: `{"name":"app"}`, wantVersion: true},
		{name: "packageManager decides alone", packageJSON: `{"name":"app","packageManager":"pnpm@10.12.1"}`, wantVersion: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(tt.packageJSON), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := ciGithubStep(dir, jsfw("nextjs"), packagemanager.PNPM, false).Fn(); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dir, ".github", "workflows", "ci.yml"))
			if err != nil {
				t.Fatal(err)
			}
			got := string(data)
			for _, want := range []string{"actions/checkout@v7", "actions/setup-node@v7", "pnpm/action-setup@v6"} {
				if !strings.Contains(got, want) {
					t.Errorf("ci.yml is missing %s", want)
				}
			}
			if strings.Contains(got, "version: latest") != tt.wantVersion {
				t.Errorf("version: latest present = %v, want %v:\n%s", !tt.wantVersion, tt.wantVersion, got)
			}
		})
	}
}

func TestFrameworkSteps_ViteLanguage(t *testing.T) {
	tests := map[string]string{
		"react-vite":      "--template react-ts",
		"react-vite-js":   "--template react ",
		"vue-vite-js":     "--template vue ",
		"svelte-vite-js":  "--template svelte ",
		"vanilla-vite-js": "--template vanilla ",
	}
	for id, want := range tests {
		steps := frameworkSteps("/tmp/x/app", jsfw(id), packagemanager.PNPM)
		if len(steps) != 1 || !strings.Contains(steps[0].Label+" ", want) {
			t.Errorf("%s: steps = %v, want %q", id, stepLabels(steps), want)
		}
	}
}

func TestFrameworkSteps_PassChosenOptions(t *testing.T) {
	frameworks, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range frameworks {
		if len(f.Options) == 0 {
			continue
		}
		for _, pm := range []packagemanager.PM{packagemanager.NPM, packagemanager.PNPM} {
			var ids []string
			for _, o := range f.Options {
				ids = append(ids, o.ID)
			}
			if err := f.Choose(ids); err != nil {
				t.Fatal(err)
			}
			steps := frameworkSteps("/tmp/x/app", f, pm)
			label := stepLabels(steps)[0]
			if !strings.Contains(label, strings.Join(f.OptionArgs(), " ")) {
				t.Errorf("%s with %s: %q does not pass %v", f.ID, pm, label, f.OptionArgs())
			}
			if f.ID == "astro" && (pm == packagemanager.NPM) != strings.Contains(label, " -- ") {
				t.Errorf("astro with %s: %q, only npm forwards flags after --", pm, label)
			}
		}
	}
}

func TestFrameworkSteps_PinTheReleaseCycle(t *testing.T) {
	tests := map[string]struct{ cycle, want string }{
		"laravel":          {"12", "composer create-project laravel/laravel:^12.0 app"},
		"symfony":          {"7.4", "symfony new app --webapp --version=7.4.*"},
		"symfony-skeleton": {"7.4", "symfony new app --version=7.4.*"},
		"api-platform":     {"7.4", "composer create-project symfony/skeleton:7.4.* app"},
		"drupal":           {"11.4", "composer create-project drupal/recommended-project:~11.4.0 app"},
		"nextjs":           {"15", "npx create-next-app@15 app --use-npm"},
	}
	frameworks, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range frameworks {
		tt, ok := tests[f.ID]
		if f.EOLProduct == "" {
			continue
		}
		if !ok {
			t.Errorf("%s has releases but no test: check its create command takes the version", f.ID)
			continue
		}
		latest := stepLabels(frameworkSteps("/tmp/x/app", f, packagemanager.NPM))[0]
		f.Version = tt.cycle
		if got := stepLabels(frameworkSteps("/tmp/x/app", f, packagemanager.NPM))[0]; got != tt.want {
			t.Errorf("%s at %s: %q, want %q", f.ID, tt.cycle, got, tt.want)
		}
		if strings.Contains(latest, tt.cycle) {
			t.Errorf("%s without a version should create the latest: %q", f.ID, latest)
		}
	}
}
