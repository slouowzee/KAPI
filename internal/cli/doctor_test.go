package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/slouowzee/kapi/internal/config"
)

// healthyEnv is a machine where every check passes.
func healthyEnv() doctorEnv {
	return doctorEnv{
		lookPath:    func(file string) (string, error) { return "/usr/bin/" + file, nil },
		version:     func(context.Context, string) string { return "1.2.3" },
		gitConfig:   func(string) string { return "set" },
		tokenSource: func() (string, string) { return "tok", "config" },
		scopes: func(context.Context) (config.TokenScopes, error) {
			return config.TokenScopes{Repo: true, WriteSSHSigningKey: true, WriteGPGKey: true}, nil
		},
		loadConfig: func() error { return nil },
		wrapper:    func() bool { return true },

		gitlabToken:  func() (string, string) { return "glpat", "GITLAB_TOKEN" },
		gitlabScopes: func(context.Context, string) ([]string, error) { return []string{"api", "read_user"}, nil },
	}
}

func TestRunDoctor(t *testing.T) {
	tests := []struct {
		name   string
		modify func(*doctorEnv)
		want   map[string]checkStatus // label → status; other checks must be OK
	}{
		{name: "healthy", modify: func(*doctorEnv) {}},
		{
			name: "git missing fails and skips identity",
			modify: func(e *doctorEnv) {
				e.lookPath = func(file string) (string, error) {
					if file == "git" {
						return "", errors.New("not found")
					}
					return "/usr/bin/" + file, nil
				}
			},
			want: map[string]checkStatus{"git not found": CHECK_FAIL},
		},
		{
			name: "other tool missing warns",
			modify: func(e *doctorEnv) {
				e.lookPath = func(file string) (string, error) {
					if file == "composer" {
						return "", errors.New("not found")
					}
					return "/usr/bin/" + file, nil
				}
			},
			want: map[string]checkStatus{"composer not found": CHECK_WARN},
		},
		{
			name:   "git identity missing fails",
			modify: func(e *doctorEnv) { e.gitConfig = func(string) string { return "" } },
			want: map[string]checkStatus{
				"user.name is not set":  CHECK_FAIL,
				"user.email is not set": CHECK_FAIL,
			},
		},
		{
			name:   "unreadable config fails",
			modify: func(e *doctorEnv) { e.loadConfig = func() error { return errors.New("bad json") } },
			want:   map[string]checkStatus{"config file unreadable: bad json": CHECK_FAIL},
		},
		{
			name: "no token warns and skips scopes",
			modify: func(e *doctorEnv) {
				e.tokenSource = func() (string, string) { return "", "" }
				e.scopes = func(context.Context) (config.TokenScopes, error) {
					t.Error("scopes fetched without a token")
					return config.TokenScopes{}, nil
				}
			},
			want: map[string]checkStatus{"no GitHub token: repository creation disabled": CHECK_WARN},
		},
		{
			name: "scope lookup error warns",
			modify: func(e *doctorEnv) {
				e.scopes = func(context.Context) (config.TokenScopes, error) { return config.TokenScopes{}, errors.New("offline") }
			},
			want: map[string]checkStatus{"could not check the token scopes: offline": CHECK_WARN},
		},
		{
			name: "missing repo scope fails, signing scopes warn",
			modify: func(e *doctorEnv) {
				e.scopes = func(context.Context) (config.TokenScopes, error) { return config.TokenScopes{}, nil }
			},
			want: map[string]checkStatus{
				"scope repo missing":                  CHECK_FAIL,
				"scope write:ssh_signing_key missing": CHECK_WARN,
				"scope write:gpg_key missing":         CHECK_WARN,
			},
		},
		{
			name: "no GitLab token warns and skips scopes",
			modify: func(e *doctorEnv) {
				e.gitlabToken = func() (string, string) { return "", "" }
				e.gitlabScopes = func(context.Context, string) ([]string, error) {
					t.Error("GitLab scopes fetched without a token")
					return nil, nil
				}
			},
			want: map[string]checkStatus{"no GitLab token: GitLab project creation disabled": CHECK_WARN},
		},
		{
			name: "GitLab token without api scope warns",
			modify: func(e *doctorEnv) {
				e.gitlabScopes = func(context.Context, string) ([]string, error) { return []string{"read_api"}, nil }
			},
			want: map[string]checkStatus{"scope api missing": CHECK_WARN},
		},
		{
			name: "GitLab scope lookup error warns",
			modify: func(e *doctorEnv) {
				e.gitlabScopes = func(context.Context, string) ([]string, error) { return nil, errors.New("HTTP 401") }
			},
			want: map[string]checkStatus{"could not check the token scopes: HTTP 401": CHECK_WARN},
		},
		{
			name:   "no shell wrapper warns",
			modify: func(e *doctorEnv) { e.wrapper = func() bool { return false } },
			want:   map[string]checkStatus{"shell integration not loaded: no cd into new projects": CHECK_WARN},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := healthyEnv()
			tt.modify(&env)
			seen := map[string]bool{}
			for _, c := range runDoctor(context.Background(), env) {
				want, listed := tt.want[c.label]
				if !listed {
					want = CHECK_OK
				}
				if c.status != want {
					t.Errorf("%q: status %d, want %d", c.label, c.status, want)
				}
				seen[c.label] = true
			}
			for label := range tt.want {
				if !seen[label] {
					t.Errorf("missing check %q", label)
				}
			}
		})
	}
}

func TestRunDoctor_SkipsIdentityWithoutGit(t *testing.T) {
	env := healthyEnv()
	env.lookPath = func(string) (string, error) { return "", errors.New("not found") }
	env.gitConfig = func(string) string {
		t.Error("git config read without git")
		return ""
	}
	runDoctor(context.Background(), env)
}

func TestRunDoctor_ToolVersionInLabel(t *testing.T) {
	env := healthyEnv()
	checks := runDoctor(context.Background(), env)
	if checks[0].label != "git 1.2.3" {
		t.Errorf("first label = %q, want %q", checks[0].label, "git 1.2.3")
	}
}
