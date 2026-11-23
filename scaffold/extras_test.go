package scaffold

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/gitconfig"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/registry"
)

// stubExtrasEnv replaces the network, git and node lookups.
func stubExtrasEnv(t *testing.T, login string, loginErr error, identity map[string]string) {
	t.Helper()
	origLicense, origLogin, origIdentity, origNode := fetchLicense, lookupLogin, gitIdentity, nodeVersion
	t.Cleanup(func() {
		fetchLicense, lookupLogin, gitIdentity, nodeVersion = origLicense, origLogin, origIdentity, origNode
	})
	fetchLicense = func(_ context.Context, key string) (string, error) {
		return "License " + key + "\nCopyright (c) [year] [fullname]\n", nil
	}
	lookupLogin = func(context.Context, string) (string, error) { return login, loginErr }
	gitIdentity = func(_, key string) string { return identity[key] }
	nodeVersion = func(context.Context) (string, error) { return "v26.13.1", nil }
}

func runExtraSteps(t *testing.T, steps []Step) {
	t.Helper()
	for _, s := range steps {
		if err := s.Fn(); err != nil {
			t.Fatalf("%s: %v", s.Label, err)
		}
	}
}

func readFile(t *testing.T, dir, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

func TestExtraSteps_AllFiles(t *testing.T) {
	stubExtrasEnv(t, "octocat", nil, map[string]string{"user.name": "Ada Lovelace", "user.email": "ada@example.com"})
	dir := filepath.Join(t.TempDir(), "my-app")
	all := extras.Extras{
		License: extras.LICENSE_MIT, Updates: extras.UPDATES_DEPENDABOT,
		Readme: true, Gitattributes: true, Nvmrc: true, Security: true, CodeOfConduct: true, Codeowners: true, ReleasePlease: true,
	}
	runExtraSteps(t, extraSteps(dir, jsfw("nextjs"), packagemanager.PNPM, gitconfig.GitConfig{CI: "github"}, all))

	year := strconv.Itoa(time.Now().Year())
	checks := map[string][]string{
		"LICENSE":                              {"License mit", "Copyright (c) " + year + " Ada Lovelace"},
		".github/dependabot.yml":               {"package-ecosystem: npm", "package-ecosystem: github-actions"},
		"README.md":                            {"# my-app", "pnpm install", "pnpm run dev"},
		".gitattributes":                       {"* text=auto eol=lf"},
		".nvmrc":                               {"26\n"},
		"SECURITY.md":                          {"email ada@example.com"},
		"CODE_OF_CONDUCT.md":                   {"Contributor Covenant 3.0", "ada@example.com"},
		"CODEOWNERS":                           {"* @octocat"},
		".github/workflows/release-please.yml": {"release-please-action@v5", "release-type: node"},
	}
	for rel, wants := range checks {
		got := readFile(t, dir, rel)
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s = %q, want it to contain %q", rel, got, want)
			}
		}
	}
}

func TestExtraSteps_PHP(t *testing.T) {
	stubExtrasEnv(t, "", errors.New("no token"), nil)
	dir := t.TempDir()
	ex := extras.Extras{License: extras.LICENSE_APACHE, Updates: extras.UPDATES_DEPENDABOT, Gitattributes: true, Nvmrc: true, Codeowners: true, ReleasePlease: true}
	steps := extraSteps(dir, registry.Framework{ID: "laravel", Name: "Laravel", Ecosystem: "php"}, packagemanager.None, gitconfig.GitConfig{CI: "gitlab"}, ex)
	if hasLabel(steps, "write .nvmrc") {
		t.Error("no .nvmrc for a PHP project")
	}
	runExtraSteps(t, steps)

	if got := readFile(t, dir, "LICENSE"); !strings.Contains(got, "[year] [fullname]") {
		t.Errorf("Apache-2.0 text must stay verbatim, got %q", got)
	}
	if got := readFile(t, dir, ".github/dependabot.yml"); !strings.Contains(got, "composer") || strings.Contains(got, "github-actions") {
		t.Errorf("dependabot = %q, want composer only without GitHub Actions CI", got)
	}
	if got := readFile(t, dir, ".gitattributes"); !strings.Contains(got, "/tests export-ignore") {
		t.Errorf(".gitattributes = %q, want export-ignore rules", got)
	}
	if got := readFile(t, dir, "CODEOWNERS"); !strings.Contains(got, "# * @owner") {
		t.Errorf("CODEOWNERS = %q, want the placeholder without a login", got)
	}
	if got := readFile(t, dir, ".github/workflows/release-please.yml"); !strings.Contains(got, "release-type: php") {
		t.Errorf("release-please = %q", got)
	}
}

func TestExtraSteps_KeepsExistingFiles(t *testing.T) {
	stubExtrasEnv(t, "", nil, nil)
	dir := t.TempDir()
	for _, f := range []string{"README.md", ".gitattributes"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("framework"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runExtraSteps(t, extraSteps(dir, jsfw("nextjs"), packagemanager.NPM, gitconfig.GitConfig{}, extras.Extras{Readme: true, Gitattributes: true}))
	for _, f := range []string{"README.md", ".gitattributes"} {
		if got := readFile(t, dir, f); got != "framework" {
			t.Errorf("%s = %q, want the framework's file kept", f, got)
		}
	}
}

func TestExtraSteps_Updates(t *testing.T) {
	stubExtrasEnv(t, "", nil, nil)
	dir := t.TempDir()
	runExtraSteps(t, extraSteps(dir, jsfw("nextjs"), packagemanager.Bun, gitconfig.GitConfig{}, extras.Extras{Updates: extras.UPDATES_RENOVATE}))
	if got := readFile(t, dir, "renovate.json"); !strings.Contains(got, "config:recommended") {
		t.Errorf("renovate.json = %q", got)
	}
	if got := dependabotConfig(jsfw("nextjs"), packagemanager.Bun, false); !strings.Contains(got, "package-ecosystem: bun") {
		t.Errorf("dependabot for bun = %q", got)
	}
}

func TestExtraSteps_LicenseErrorFails(t *testing.T) {
	stubExtrasEnv(t, "", nil, nil)
	fetchLicense = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	steps := extraSteps(t.TempDir(), jsfw("nextjs"), packagemanager.NPM, gitconfig.GitConfig{}, extras.Extras{License: extras.LICENSE_MIT})
	if err := steps[0].Fn(); err == nil {
		t.Error("a license that cannot be fetched must fail the step")
	}
}

func TestPlan_ExtrasBeforeCommitAndNvmrcCI(t *testing.T) {
	stubExtrasEnv(t, "", nil, nil)
	cfg := gitconfig.GitConfig{InitLocal: true, InitialCommit: true, CI: "github"}
	steps := Plan("/tmp/x/app", jsfw("nextjs"), nil, cfg, packagemanager.NPM, extras.Extras{Security: true, Nvmrc: true})
	labels := stepLabels(steps)
	security, commit := -1, -1
	for i, l := range labels {
		if l == "write SECURITY.md" {
			security = i
		}
		if strings.Contains(l, "git commit") {
			commit = i
		}
	}
	if security < 0 || commit < 0 || security > commit {
		t.Errorf("labels = %v, want SECURITY.md written before the initial commit", labels)
	}

	dir := t.TempDir()
	if err := ciGithubStep(dir, jsfw("nextjs"), packagemanager.NPM, true).Fn(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dir, ".github/workflows/ci.yml"); !strings.Contains(got, "node-version-file: .nvmrc") || strings.Contains(got, "node-version: '24'") {
		t.Errorf("ci.yml must read the .nvmrc, got:\n%s", got)
	}
}

func TestExtraSteps_DockerAndDevcontainer(t *testing.T) {
	stubExtrasEnv(t, "", nil, nil)
	dir := t.TempDir()
	ex := extras.Extras{Docker: true, Devcontainer: true}
	runExtraSteps(t, extraSteps(dir, jsfw("nuxt"), packagemanager.NPM, gitconfig.GitConfig{}, ex))
	for _, f := range []string{"Dockerfile", "compose.yaml", ".dockerignore", ".devcontainer/devcontainer.json"} {
		readFile(t, dir, f)
	}

	steps := extraSteps(t.TempDir(), jsfw("electron"), packagemanager.NPM, gitconfig.GitConfig{}, ex)
	if hasLabel(steps, "write Dockerfile") || !hasLabel(steps, "write .devcontainer") {
		t.Errorf("electron steps = %v, want the devcontainer only", stepLabels(steps))
	}
}
