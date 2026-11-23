package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/gitlab"
	"github.com/slouowzee/kapi/tui/styles"
)

type checkStatus int

const (
	CHECK_OK checkStatus = iota
	CHECK_WARN
	CHECK_FAIL
)

type check struct {
	section string
	status  checkStatus
	label   string
	hint    string
}

// doctorEnv holds every side effect of the checks so tests can stub them.
type doctorEnv struct {
	lookPath    func(file string) (string, error)
	version     func(ctx context.Context, tool string) string
	gitConfig   func(key string) string
	tokenSource func() (token, source string)
	scopes      func(ctx context.Context) (config.TokenScopes, error)
	loadConfig  func() error
	wrapper     func() bool

	gitlabToken  func() (token, source string)
	gitlabScopes func(ctx context.Context, token string) ([]string, error)
}

var defaultDoctorEnv = doctorEnv{
	lookPath:    exec.LookPath,
	version:     toolVersion,
	gitConfig:   globalGitConfig,
	tokenSource: config.GithubTokenSource,
	scopes:      config.FetchTokenScopes,
	loadConfig:  func() error { _, err := config.Load(); return err },
	wrapper:     func() bool { return os.Getenv("KAPI_SHELL_WRAPPER") == "1" },

	gitlabToken:  gitlabTokenSource,
	gitlabScopes: gitlab.FetchScopes,
}

// gitlabTokenSource mirrors config.GitlabToken and tells where the token
// comes from.
func gitlabTokenSource() (string, string) {
	if tok := os.Getenv("GITLAB_TOKEN"); tok != "" {
		return tok, "GITLAB_TOKEN"
	}
	if tok := config.GitlabToken(); tok != "" {
		return tok, "config"
	}
	return "", ""
}

// doctorTools lists every executable a kapi run may call, with what a
// missing one disables.
var doctorTools = []struct{ name, missing string }{
	{"git", "needed by every git step"},
	{"node", "needed by npm, pnpm and yarn"},
	{"npm", ""},
	{"pnpm", ""},
	{"yarn", ""},
	{"bun", ""},
	{"php", "needed by PHP frameworks"},
	{"composer", "needed by PHP frameworks"},
	{"symfony", "needed by the Symfony framework"},
	{"laravel", "needed by the Laravel starter kits"},
	{"cargo", "needed by Tauri"},
}

// doctorTimeout bounds each external call so a hung tool or an offline
// machine does not stall the report.
const doctorTimeout = 4 * time.Second

func HandleDoctor(args []string) {
	if len(args) > 0 {
		if args[0] != "--help" && args[0] != "-h" {
			fmt.Fprintln(os.Stderr, styles.ErrorStyle.Render("Unknown argument: "+args[0]))
			printDoctorHelp()
			os.Exit(1)
		}
		printDoctorHelp()
		return
	}

	checks := runDoctor(context.Background(), defaultDoctorEnv)
	printChecks(checks)
	for _, c := range checks {
		if c.status == CHECK_FAIL {
			os.Exit(1)
		}
	}
}

func printDoctorHelp() {
	fmt.Println(styles.MutedStyle.Render("  Usage:"))
	fmt.Println("    " + styles.SelectedStyle.Render("kapi doctor") + "    Check the tools, git identity, GitHub and GitLab tokens and shell integration")
	fmt.Println()
	fmt.Println("  " + styles.DimStyle.Render("Exits with status 1 when a check fails."))
}

func runDoctor(ctx context.Context, env doctorEnv) []check {
	var checks []check
	add := func(section string, status checkStatus, label, hint string) {
		checks = append(checks, check{section, status, label, hint})
	}

	hasGit := false
	for _, tool := range doctorTools {
		if _, err := env.lookPath(tool.name); err != nil {
			status := CHECK_WARN
			if tool.name == "git" {
				status = CHECK_FAIL
			}
			add("Tools", status, tool.name+" not found", tool.missing)
			continue
		}
		if tool.name == "git" {
			hasGit = true
		}
		vctx, cancel := context.WithTimeout(ctx, doctorTimeout)
		label := strings.TrimSpace(tool.name + " " + env.version(vctx, tool.name))
		cancel()
		add("Tools", CHECK_OK, label, "")
	}

	if hasGit {
		for _, key := range []string{"user.name", "user.email"} {
			if v := env.gitConfig(key); v != "" {
				add("Git", CHECK_OK, key+" "+v, "")
			} else {
				add("Git", CHECK_FAIL, key+" is not set", "git config --global "+key+" <value>")
			}
		}
	}

	if err := env.loadConfig(); err != nil {
		add("Config", CHECK_FAIL, "config file unreadable: "+err.Error(), "fix or remove ~/.config/kapi/config.json")
	} else {
		add("Config", CHECK_OK, "config file readable", "")
	}

	if tok, source := env.tokenSource(); tok == "" {
		add("GitHub", CHECK_WARN, "no GitHub token: repository creation disabled", "kapi config github.token <token>, or gh auth login")
	} else {
		add("GitHub", CHECK_OK, "token found ("+source+")", "")
		sctx, cancel := context.WithTimeout(ctx, doctorTimeout)
		scopes, err := env.scopes(sctx)
		cancel()
		if err != nil {
			add("GitHub", CHECK_WARN, "could not check the token scopes: "+err.Error(), "")
		} else {
			// NOTE: only repo is required (repository creation); the key
			// scopes serve the optional commit-signing setup.
			for _, s := range []struct {
				ok          bool
				name, usage string
				status      checkStatus
			}{
				{scopes.Repo, "repo", "needed to create repositories", CHECK_FAIL},
				{scopes.WriteSSHSigningKey, "write:ssh_signing_key", "needed to upload SSH signing keys", CHECK_WARN},
				{scopes.WriteGPGKey, "write:gpg_key", "needed to upload GPG keys", CHECK_WARN},
			} {
				if s.ok {
					add("GitHub", CHECK_OK, "scope "+s.name, "")
				} else {
					add("GitHub", s.status, "scope "+s.name+" missing", s.usage)
				}
			}
		}
	}

	if tok, source := env.gitlabToken(); tok == "" {
		add("GitLab", CHECK_WARN, "no GitLab token: GitLab project creation disabled", "kapi config gitlab.token <token>")
	} else {
		add("GitLab", CHECK_OK, "token found ("+source+")", "")
		sctx, cancel := context.WithTimeout(ctx, doctorTimeout)
		scopes, err := env.gitlabScopes(sctx, tok)
		cancel()
		switch {
		case err != nil:
			add("GitLab", CHECK_WARN, "could not check the token scopes: "+err.Error(), "")
		case slices.Contains(scopes, "api"):
			add("GitLab", CHECK_OK, "scope api", "")
		default:
			// NOTE: a warning, as in the preflight: the GitLab docs do not
			// name the scope project creation needs.
			add("GitLab", CHECK_WARN, "scope api missing", "likely needed to create projects")
		}
	}

	if env.wrapper() {
		add("Shell", CHECK_OK, "shell integration loaded", "")
	} else {
		add("Shell", CHECK_WARN, "shell integration not loaded: no cd into new projects", "see kapi shell-init --help")
	}

	return checks
}

func printChecks(checks []check) {
	section := ""
	for _, c := range checks {
		if c.section != section {
			if section != "" {
				fmt.Println()
			}
			section = c.section
			fmt.Println("  " + styles.TitleStyle.Render(section))
		}
		var mark string
		switch c.status {
		case CHECK_OK:
			mark = styles.SuccessStyle.Render("✓")
		case CHECK_WARN:
			mark = styles.SubtitleStyle.Render("!")
		default:
			mark = styles.ErrorStyle.Render("✗")
		}
		line := "    " + mark + " " + c.label
		if c.hint != "" {
			line += "  " + styles.DimStyle.Render(c.hint)
		}
		fmt.Println(line)
	}
}

var versionPattern = regexp.MustCompile(`\d+\.\d+(\.\d+)?`)

// toolVersion returns the first version number printed by `tool --version`,
// or "" when there is none.
func toolVersion(ctx context.Context, tool string) string {
	// NOTE: the exit status is ignored: the Symfony CLI prints its version
	// but exits with 1.
	out, _ := exec.CommandContext(ctx, tool, "--version").Output()
	return versionPattern.FindString(string(out))
}

func globalGitConfig(key string) string {
	out, err := exec.Command("git", "config", "--get", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
