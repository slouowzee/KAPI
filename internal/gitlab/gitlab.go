// Package gitlab wraps the GitLab REST calls kapi needs to create remotes.
package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// ponytail: gitlab.com only; read the base URL from the config when a
// self-hosted instance is needed.
const (
	apiURL        = "https://gitlab.com/api/v4"
	clientTimeout = 15 * time.Second
)

var ErrNoToken = errors.New("GitLab token not configured — run: kapi config gitlab.token <token>")

// Repo holds the remote URLs of a project.
type Repo struct {
	SSHURL     string `json:"ssh_url_to_repo"`
	HTTPURL    string `json:"http_url_to_repo"`
	Visibility string `json:"visibility"`
	Empty      bool   `json:"empty_repo"`
}

// CreateRepo creates a project in the namespace of the token's user. When
// the name is taken by an empty project of that user with the same
// visibility (left behind by a previous kapi run that failed later on), that
// project is reused.
func CreateRepo(ctx context.Context, token, name string, private bool) (Repo, error) {
	if token == "" {
		return Repo{}, ErrNoToken
	}
	visibility := "public"
	if private {
		visibility = "private"
	}

	body, err := json.Marshal(map[string]any{"name": name, "path": name, "visibility": visibility})
	if err != nil {
		return Repo{}, fmt.Errorf("encode GitLab API request body: %w", err)
	}

	client := &http.Client{Timeout: clientTimeout}
	resp, data, err := do(ctx, client, token, http.MethodPost, apiURL+"/projects", body)
	if err != nil {
		return Repo{}, err
	}

	// NOTE: the docs give no status for a taken name; GitLab answers 400
	// with the field errors, so any 4xx but auth errors tries the reuse.
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden && resp.StatusCode < 500 {
			if repo, ok := reusableRepo(ctx, client, token, name, visibility); ok {
				return repo, nil
			}
		}
		return Repo{}, fmt.Errorf("could not create GitLab project %q (HTTP %d): %s", name, resp.StatusCode, apiMessage(data))
	}

	var repo Repo
	if err := json.Unmarshal(data, &repo); err != nil || repo.SSHURL == "" {
		return Repo{}, errors.New("could not parse repository URLs from GitLab response")
	}
	return repo, nil
}

func reusableRepo(ctx context.Context, client *http.Client, token, name, visibility string) (Repo, bool) {
	username, err := username(ctx, client, token)
	if err != nil {
		return Repo{}, false
	}

	resp, data, err := do(ctx, client, token, http.MethodGet, apiURL+"/projects/"+url.PathEscape(username+"/"+name), nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		return Repo{}, false
	}
	var repo Repo
	if json.Unmarshal(data, &repo) != nil || repo.SSHURL == "" {
		return Repo{}, false
	}
	// NOTE: reusing a public project when a private one was requested would
	// publish the code.
	if !repo.Empty || repo.Visibility != visibility {
		return Repo{}, false
	}
	return repo, true
}

// Username returns the username of the token's user.
func Username(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", ErrNoToken
	}
	return username(ctx, &http.Client{Timeout: clientTimeout}, token)
}

func username(ctx context.Context, client *http.Client, token string) (string, error) {
	resp, data, err := do(ctx, client, token, http.MethodGet, apiURL+"/user", nil)
	if err != nil {
		return "", err
	}
	var user struct {
		Username string `json:"username"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(data, &user) != nil || user.Username == "" {
		return "", fmt.Errorf("GitLab API (HTTP %d): %s", resp.StatusCode, apiMessage(data))
	}
	return user.Username, nil
}

// FetchScopes returns the scopes of the personal access token.
func FetchScopes(ctx context.Context, token string) ([]string, error) {
	if token == "" {
		return nil, ErrNoToken
	}
	client := &http.Client{Timeout: clientTimeout}
	resp, data, err := do(ctx, client, token, http.MethodGet, apiURL+"/personal_access_tokens/self", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitLab API: HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Scopes []string `json:"scopes"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("parse GitLab token info: %w", err)
	}
	return payload.Scopes, nil
}

func do(ctx context.Context, client *http.Client, token, method, url string, body []byte) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, nil, fmt.Errorf("build GitLab API request: %w", err)
	}
	req.Header.Set("PRIVATE-TOKEN", token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("GitLab API request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("read GitLab API response: %w", err)
	}
	return resp, data, nil
}

// apiMessage flattens a GitLab error: "message" is either a string or a map
// of field names to error lists, e.g. {"path": ["has already been taken"]}.
func apiMessage(data []byte) string {
	var payload struct {
		Message json.RawMessage `json:"message"`
		Error   string          `json:"error"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return strings.TrimSpace(string(data))
	}
	var text string
	if json.Unmarshal(payload.Message, &text) == nil && text != "" {
		return text
	}
	var fields map[string][]string
	if json.Unmarshal(payload.Message, &fields) == nil && len(fields) > 0 {
		var parts []string
		for field, errs := range fields {
			parts = append(parts, field+" "+strings.Join(errs, ", "))
		}
		sort.Strings(parts)
		return strings.Join(parts, "; ")
	}
	if payload.Error != "" {
		return payload.Error
	}
	return strings.TrimSpace(string(data))
}
