package scaffold

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/gitconfig"
	"github.com/slouowzee/kapi/internal/github"
	"github.com/slouowzee/kapi/internal/gitlab"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/registry"
)

// These are variables so tests run without the network, git or node.
var (
	fetchLicense = func(ctx context.Context, key string) (string, error) {
		return github.License(ctx, config.GithubToken(), key)
	}
	lookupLogin = func(ctx context.Context, host string) (string, error) {
		if host == "gitlab" {
			return gitlab.Username(ctx, config.GitlabToken())
		}
		return github.Login(ctx, config.GithubToken())
	}
	gitIdentity = func(dir, key string) string { return gitConfigValue(existingDir(dir), key) }
	nodeVersion = func(ctx context.Context) (string, error) {
		out, err := exec.CommandContext(ctx, "node", "--version").Output()
		return strings.TrimSpace(string(out)), err
	}
)

const extrasTimeout = 15 * time.Second

// ExtraSteps writes the extra files ex into targetDir, a new project or an
// existing one.
func ExtraSteps(targetDir string, fw registry.Framework, pm packagemanager.PM, gitCfg gitconfig.GitConfig, ex extras.Extras) []Step {
	var steps []Step
	add := func(label string, fn func(ctx context.Context) error) {
		steps = append(steps, Step{Label: label, Fn: func() error {
			ctx, cancel := context.WithTimeout(context.Background(), extrasTimeout)
			defer cancel()
			return fn(ctx)
		}})
	}
	write := func(rel, content string) error { return writeFileFn(targetDir, rel, content)() }
	email := gitIdentity(targetDir, "user.email")

	if ex.License != "" {
		add("write LICENSE ("+extras.LicenseLabel(ex.License)+")", func(ctx context.Context) error {
			text, err := fetchLicense(ctx, ex.License)
			if err != nil {
				return err
			}
			// NOTE: only MIT carries placeholders to fill; the bracketed text
			// of Apache-2.0 and GPL-3.0 is the "how to apply" appendix and
			// belongs in the file as is.
			if ex.License == extras.LICENSE_MIT {
				text = strings.ReplaceAll(text, "[year]", strconv.Itoa(time.Now().Year()))
				if name := gitIdentity(targetDir, "user.name"); name != "" {
					text = strings.ReplaceAll(text, "[fullname]", name)
				}
			}
			return write("LICENSE", text)
		})
	}

	switch ex.Updates {
	case extras.UPDATES_DEPENDABOT:
		add("write .github/dependabot.yml", func(context.Context) error {
			return write(filepath.Join(".github", "dependabot.yml"), dependabotConfig(fw, pm, gitCfg.CI == "github"))
		})
	case extras.UPDATES_RENOVATE:
		add("write renovate.json", func(context.Context) error { return write("renovate.json", renovateConfig) })
	}

	if ex.Readme {
		add("write README.md (if missing)", func(context.Context) error {
			return writeIfMissing(targetDir, "README.md", readme(filepath.Base(targetDir), fw, pm))
		})
	}
	if ex.Gitattributes {
		add("write .gitattributes (if missing)", func(context.Context) error {
			return writeIfMissing(targetDir, ".gitattributes", gitattributes(fw))
		})
	}
	if ex.Nvmrc && fw.Ecosystem == "js" {
		add("write .nvmrc", func(ctx context.Context) error {
			v, err := nodeVersion(ctx)
			if err != nil {
				return fmt.Errorf("read the Node version: %w", err)
			}
			major, _, _ := strings.Cut(strings.TrimPrefix(v, "v"), ".")
			if major == "" {
				return fmt.Errorf("unexpected Node version %q", v)
			}
			return write(".nvmrc", major+"\n")
		})
	}
	if ex.Security {
		add("write SECURITY.md", func(context.Context) error { return write("SECURITY.md", securityPolicy(email)) })
	}
	if ex.CodeOfConduct {
		add("write CODE_OF_CONDUCT.md", func(context.Context) error { return write("CODE_OF_CONDUCT.md", codeOfConduct(email)) })
	}
	if ex.Codeowners {
		add("write CODEOWNERS", func(ctx context.Context) error {
			// NOTE: a missing token must not fail the scaffold: the file is
			// written with a placeholder to fill in.
			login, err := lookupLogin(ctx, gitCfg.RemoteHost)
			if err != nil || login == "" {
				return write("CODEOWNERS", "# kapi could not find your username: replace owner and uncomment.\n# * @owner\n")
			}
			return write("CODEOWNERS", "* @"+login+"\n")
		})
	}
	if ex.Docker && DockerSupported(fw.ID) {
		add("write Dockerfile, compose.yaml and .dockerignore", func(context.Context) error {
			for rel, content := range map[string]string{
				"Dockerfile":    dockerfile(fw, pm),
				"compose.yaml":  composeFile(fw),
				".dockerignore": dockerignore(fw),
			} {
				if err := write(rel, content); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if ex.Devcontainer {
		add("write .devcontainer/devcontainer.json", func(context.Context) error {
			return write(filepath.Join(".devcontainer", "devcontainer.json"), devcontainer(filepath.Base(targetDir), fw, pm))
		})
	}
	if ex.ReleasePlease {
		add("write .github/workflows/release-please.yml", func(context.Context) error {
			return write(filepath.Join(".github", "workflows", "release-please.yml"), releasePleaseWorkflow(fw))
		})
	}
	return steps
}

// writeIfMissing keeps a file the framework already created.
func writeIfMissing(targetDir, rel, content string) error {
	if _, err := os.Stat(filepath.Join(targetDir, rel)); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeFileFn(targetDir, rel, content)()
}

func dependabotConfig(fw registry.Framework, pm packagemanager.PM, githubActions bool) string {
	ecosystem := "npm" // NOTE: Dependabot's npm ecosystem also covers pnpm and Yarn.
	switch {
	case fw.Ecosystem == "php":
		ecosystem = "composer"
	case pm == packagemanager.Bun:
		ecosystem = "bun"
	}
	entry := func(eco string) string {
		return fmt.Sprintf("  - package-ecosystem: %s\n    directory: /\n    schedule:\n      interval: weekly\n", eco)
	}
	out := "version: 2\nupdates:\n" + entry(ecosystem)
	if githubActions {
		out += entry("github-actions")
	}
	return out
}

const renovateConfig = `{
  "$schema": "https://docs.renovatebot.com/renovate-schema.json",
  "extends": ["config:recommended"]
}
`

func readme(name string, fw registry.Framework, pm packagemanager.PM) string {
	commands := "composer install"
	if fw.Ecosystem == "js" {
		if pm == packagemanager.None {
			pm = packagemanager.NPM
		}
		commands = pm.String() + " install\n" + pm.String() + " run dev"
	}
	built := ""
	if fw.Name != "" {
		built = "Built with " + fw.Name + ".\n\n"
	}
	return fmt.Sprintf("# %s\n\n%s## Getting started\n\n```bash\n%s\n```\n", name, built, commands)
}

func gitattributes(fw registry.Framework) string {
	out := "* text=auto eol=lf\n"
	if fw.Ecosystem == "php" {
		// NOTE: keeps tests and tooling out of the archive Composer
		// downloads if the project is ever published as a package.
		out += "\n/.github export-ignore\n/tests export-ignore\n/.gitattributes export-ignore\n/.gitignore export-ignore\n/phpunit.xml.dist export-ignore\n"
	}
	return out
}

func securityPolicy(email string) string {
	contact := "contact the maintainers privately"
	if email != "" {
		contact = "email " + email
	}
	return "# Security policy\n\n## Reporting a vulnerability\n\n" +
		"Please do not open a public issue for a security problem: " + contact +
		" with a description and the steps to reproduce it.\n\nOnly the latest release receives security fixes.\n"
}

func codeOfConduct(email string) string {
	out := "# Code of conduct\n\nThis project follows the [Contributor Covenant 3.0](https://www.contributor-covenant.org/version/3/0/code_of_conduct/).\n"
	if email != "" {
		out += "\nReport unacceptable behavior to " + email + ".\n"
	}
	return out
}

func releasePleaseWorkflow(fw registry.Framework) string {
	releaseType := "node"
	if fw.Ecosystem == "php" {
		releaseType = "php"
	}
	return `name: release-please

on:
  push:
    branches: [main, master]

permissions:
  contents: write
  issues: write
  pull-requests: write

jobs:
  release-please:
    runs-on: ubuntu-latest
    steps:
      - uses: googleapis/release-please-action@v5
        with:
          release-type: ` + releaseType + "\n"
}
