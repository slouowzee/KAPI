// Package github wraps the GitHub REST calls kapi needs to create remotes.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/slouowzee/kapi/internal/config"
)

const (
	apiURL        = "https://api.github.com"
	clientTimeout = 15 * time.Second
)

var ErrNoToken = errors.New("GitHub token not configured — run: kapi config github.token <token>")

// Repo holds the remote URLs of a repository.
type Repo struct {
	SSHURL   string `json:"ssh_url"`
	CloneURL string `json:"clone_url"`
	Private  bool   `json:"private"`
}

// CreateRepo creates a repository for the authenticated user. When the name is
// already taken by an empty repository of that user with the same visibility
// (typically left behind by a previous kapi run that failed later on), that
// repository is reused.
func CreateRepo(ctx context.Context, token, name string, private bool) (Repo, error) {
	if token == "" {
		return Repo{}, ErrNoToken
	}

	body, err := json.Marshal(map[string]any{"name": name, "private": private})
	if err != nil {
		return Repo{}, fmt.Errorf("encode GitHub API request body: %w", err)
	}

	client := &http.Client{Timeout: clientTimeout}
	resp, data, err := do(ctx, client, token, http.MethodPost, apiURL+"/user/repos", body)
	if err != nil {
		return Repo{}, err
	}

	switch {
	case resp.StatusCode == http.StatusUnprocessableEntity:
		if repo, ok := reusableRepo(ctx, client, token, name, private); ok {
			return repo, nil
		}
		return Repo{}, fmt.Errorf("could not create GitHub repo %q: %s", name, apiMessage(data, "the name is already used"))
	case resp.StatusCode != http.StatusCreated:
		if scopeErr := config.CheckGitHubScopeError(resp); scopeErr != nil {
			return Repo{}, scopeErr
		}
		return Repo{}, fmt.Errorf("GitHub API error (HTTP %d): %s", resp.StatusCode, apiMessage(data, string(data)))
	}

	var repo Repo
	if err := json.Unmarshal(data, &repo); err != nil || repo.SSHURL == "" {
		return Repo{}, errors.New("could not parse repository URLs from GitHub response")
	}
	return repo, nil
}

// reusableRepo returns the user's repository with that name if it has no
// branch and the requested visibility. The size field is not used: GitHub
// computes it asynchronously and reports 0 right after a push.
func reusableRepo(ctx context.Context, client *http.Client, token, name string, private bool) (Repo, bool) {
	resp, data, err := do(ctx, client, token, http.MethodGet, apiURL+"/user", nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		return Repo{}, false
	}
	var user struct {
		Login string `json:"login"`
	}
	if json.Unmarshal(data, &user) != nil || user.Login == "" {
		return Repo{}, false
	}

	repoURL := apiURL + "/repos/" + user.Login + "/" + name
	resp, data, err = do(ctx, client, token, http.MethodGet, repoURL, nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		return Repo{}, false
	}
	var repo Repo
	if json.Unmarshal(data, &repo) != nil || repo.SSHURL == "" {
		return Repo{}, false
	}
	// NOTE: reusing a public repository when a private one was requested
	// would publish the project.
	if repo.Private != private {
		return Repo{}, false
	}

	resp, data, err = do(ctx, client, token, http.MethodGet, repoURL+"/branches?per_page=1", nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		return Repo{}, false
	}
	var branches []json.RawMessage
	if json.Unmarshal(data, &branches) != nil || len(branches) > 0 {
		return Repo{}, false
	}
	return repo, true
}

func do(ctx context.Context, client *http.Client, token, method, url string, body []byte) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, nil, fmt.Errorf("build GitHub API request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("GitHub API request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("read GitHub API response: %w", err)
	}
	return resp, data, nil
}

// apiMessage extracts the most specific error message of a GitHub API error.
func apiMessage(data []byte, fallback string) string {
	var payload struct {
		Message string `json:"message"`
		Errors  []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return fallback
	}
	for _, e := range payload.Errors {
		if e.Message != "" {
			return e.Message
		}
	}
	if payload.Message != "" {
		return payload.Message
	}
	return fallback
}

// Login returns the login of the token's user.
func Login(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", ErrNoToken
	}
	resp, data, err := do(ctx, &http.Client{Timeout: clientTimeout}, token, http.MethodGet, apiURL+"/user", nil)
	if err != nil {
		return "", err
	}
	var user struct {
		Login string `json:"login"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(data, &user) != nil || user.Login == "" {
		return "", fmt.Errorf("GitHub API error (HTTP %d): %s", resp.StatusCode, apiMessage(data, "no login"))
	}
	return user.Login, nil
}

// License returns the full text of a license from the GitHub licenses API
// ("mit", "apache-2.0", "gpl-3.0"…). It works without a token, which only
// raises the rate limit.
func License(ctx context.Context, token, key string) (string, error) {
	client := &http.Client{Timeout: clientTimeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL+"/licenses/"+key, nil)
	if err != nil {
		return "", fmt.Errorf("build GitHub API request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch the %s license: %w", key, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read the %s license: %w", key, err)
	}
	var license struct {
		Body string `json:"body"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(data, &license) != nil || license.Body == "" {
		return "", fmt.Errorf("fetch the %s license: HTTP %d", key, resp.StatusCode)
	}
	return license.Body, nil
}
