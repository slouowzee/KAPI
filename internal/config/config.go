package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/slouowzee/kapi/internal/extras"
)

func GithubToken() string {
	tok, _ := GithubTokenSource()
	return tok
}

// GithubTokenSource returns the token GithubToken resolves and where it comes
// from: "GITHUB_TOKEN", "config" or "gh". Both are empty when there is none.
func GithubTokenSource() (token, source string) {
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
		return tok, "GITHUB_TOKEN"
	}
	if cfg, err := Load(); err == nil && cfg.GithubToken != "" {
		return cfg.GithubToken, "config"
	}
	if tok := ghTokenLookup(); tok != "" {
		return tok, "gh"
	}
	return "", ""
}

// GitlabToken returns the GITLAB_TOKEN environment variable, else the token
// saved in the config.
func GitlabToken() string {
	if tok := os.Getenv("GITLAB_TOKEN"); tok != "" {
		return tok
	}
	if cfg, err := Load(); err == nil {
		return cfg.GitlabToken
	}
	return ""
}

// ghTokenLookup is a variable so tests never pick up the developer's real
// gh CLI session.
var ghTokenLookup = ghAuthToken

func ghAuthToken() string {
	path, err := exec.LookPath("gh")
	if err != nil || path == "" {
		return ""
	}
	out, err := exec.Command(path, "auth", "token").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// TokenScopes lists the classic token scopes kapi relies on. SSH keys are
// registered as signing keys, which GitHub requires to verify signed commits.
type TokenScopes struct {
	Repo               bool
	WriteSSHSigningKey bool
	WriteGPGKey        bool
}

func FetchTokenScopes(ctx context.Context) (TokenScopes, error) {
	tok := GithubToken()
	if tok == "" {
		return TokenScopes{}, errors.New("no GitHub token configured")
	}

	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/user", nil)
	if err != nil {
		return TokenScopes{}, fmt.Errorf("build GitHub API request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/vnd.github+json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return TokenScopes{}, fmt.Errorf("fetch GitHub scopes: %w", err)
	}
	defer func() { _, _ = io.Copy(io.Discard, resp.Body); _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return TokenScopes{}, fmt.Errorf("GitHub API: HTTP %d", resp.StatusCode)
	}

	raw := resp.Header.Get("X-OAuth-Scopes")
	if raw == "" {
		return TokenScopes{}, errors.New("GitHub token missing required scopes")
	}

	var s TokenScopes
	for _, scope := range strings.Split(raw, ",") {
		switch strings.TrimSpace(scope) {
		case "repo":
			s.Repo = true
		case "write:ssh_signing_key", "admin:ssh_signing_key":
			s.WriteSSHSigningKey = true
		case "write:gpg_key", "admin:gpg_key":
			s.WriteGPGKey = true
		}
	}
	return s, nil
}

func CheckGitHubScopeError(resp *http.Response) error {
	if resp.StatusCode == http.StatusNotFound {
		if acc := resp.Header.Get("X-Accepted-OAuth-Scopes"); acc != "" {
			has := resp.Header.Get("X-OAuth-Scopes")
			return fmt.Errorf("GitHub token missing required scopes (has: %s, needs: %s)", has, acc)
		}
	}
	return nil
}

type Config struct {
	GithubToken           string                            `json:"github_token,omitempty"`
	GitlabToken           string                            `json:"gitlab_token,omitempty"`
	PackageManager        string                            `json:"package_manager,omitempty"`
	Favorites             map[string][]FavoritePackage      `json:"favorites,omitempty"`
	FreezeVersionPackages map[string][]FreezeVersionPackage `json:"freeze_version_packages,omitempty"`
	Presets               map[string]Preset                 `json:"presets,omitempty"`
}

// Preset is a saved set of wizard choices, replayed on any directory. What is
// specific to one project (directory, repository name, remote URL) is left out.
type Preset struct {
	Framework string   `json:"framework"`
	Options   []string `json:"options,omitempty"`
	// FrameworkVersion is a release cycle ("7.4"); empty means the latest.
	FrameworkVersion string          `json:"framework_version,omitempty"`
	Packages         []PresetPackage `json:"packages,omitempty"`
	PackageManager   string          `json:"package_manager,omitempty"`
	Git              PresetGit       `json:"git"`
	Extras           extras.Extras   `json:"extras"`
}

type PresetPackage struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

type PresetGit struct {
	Init          bool `json:"init,omitempty"`
	Gitignore     bool `json:"gitignore,omitempty"`
	InitialCommit bool `json:"initial_commit,omitempty"`
	// Remote is "", "github-private", "github-public", "gitlab-private" or
	// "gitlab-public".
	Remote string `json:"remote,omitempty"`
	HTTPS  bool   `json:"https,omitempty"`
	Collab bool   `json:"collab,omitempty"`
	// CI is "", "github" or "gitlab".
	CI string `json:"ci,omitempty"`
}

type FavoritePackage struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type FreezeVersionPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Note    string `json:"note,omitempty"`
}

// SetFrozen adds or replaces the frozen version of a package for a registry
// ("npm" or "packagist").
func (c *Config) SetFrozen(registry string, pkg FreezeVersionPackage) {
	if c.FreezeVersionPackages == nil {
		c.FreezeVersionPackages = make(map[string][]FreezeVersionPackage)
	}
	for i, f := range c.FreezeVersionPackages[registry] {
		if f.Name == pkg.Name {
			c.FreezeVersionPackages[registry][i] = pkg
			return
		}
	}
	c.FreezeVersionPackages[registry] = append(c.FreezeVersionPackages[registry], pkg)
}

// RemoveFrozen removes a frozen package from the given registry, or from any
// registry when registry is empty. It reports whether a package was removed.
func (c *Config) RemoveFrozen(registry, name string) bool {
	for reg, pkgs := range c.FreezeVersionPackages {
		if registry != "" && reg != registry {
			continue
		}
		for i, p := range pkgs {
			if p.Name != name {
				continue
			}
			if len(pkgs) == 1 {
				delete(c.FreezeVersionPackages, reg)
			} else {
				c.FreezeVersionPackages[reg] = append(pkgs[:i:i], pkgs[i+1:]...)
			}
			return true
		}
	}
	return false
}

func Load() (Config, error) {
	var cfg Config
	path, err := configPath()
	if err != nil {
		return cfg, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}

	err = json.Unmarshal(data, &cfg)
	return cfg, err
}

// writeMu serializes config writes inside the process: TUI commands run in
// concurrent goroutines and would otherwise overwrite each other's changes.
var writeMu sync.Mutex

// lockConfig serializes config writes across goroutines and kapi processes
// (e.g. the TUI and `kapi freeze` running in another terminal).
func lockConfig() (unlock func(), err error) {
	writeMu.Lock()
	path, err := configPath()
	if err != nil {
		writeMu.Unlock()
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		writeMu.Unlock()
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		writeMu.Unlock()
		return nil, fmt.Errorf("open config lock: %w", err)
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		writeMu.Unlock()
		return nil, fmt.Errorf("lock config: %w", err)
	}
	return func() {
		_ = unlockFile(f)
		_ = f.Close()
		writeMu.Unlock()
	}, nil
}

// Update loads the config, applies fn and saves the result. If the config
// cannot be read, fn is not called and nothing is written, so an unreadable
// file is never replaced by an empty config.
func Update(fn func(cfg *Config) error) error {
	unlock, err := lockConfig()
	if err != nil {
		return err
	}
	defer unlock()

	cfg, err := Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := fn(&cfg); err != nil {
		return err
	}
	return save(cfg)
}

func Save(cfg Config) error {
	unlock, err := lockConfig()
	if err != nil {
		return err
	}
	defer unlock()
	return save(cfg)
}

// save writes the config to a temporary file and renames it over the real
// one, so a crash mid-write never leaves a truncated config behind.
func save(cfg Config) error {
	path, err := configPath()
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, "config-*.json")
	if err != nil {
		return fmt.Errorf("create temporary config: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set config permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temporary config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temporary config: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

func configPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "kapi", "config.json"), nil
}
