package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/slouowzee/kapi/internal/testutil"
)

// redirectTo sends every request to ts, so no test can reach the real API.
func redirectTo(t *testing.T, ts *httptest.Server) {
	t.Helper()
	orig := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = orig })
	inner := orig
	http.DefaultTransport = testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		req2 := req.Clone(req.Context())
		req2.URL.Scheme = "http"
		req2.URL.Host = ts.Listener.Addr().String()
		return inner.RoundTrip(req2)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func TestCreateRepo_NoToken(t *testing.T) {
	if _, err := CreateRepo(context.Background(), "", "repo", false); !errors.Is(err, ErrNoToken) {
		t.Errorf("err = %v, want ErrNoToken", err)
	}
}

func TestCreateRepo_Created(t *testing.T) {
	var gotToken string
	var gotBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v4/projects" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		gotToken = r.Header.Get("PRIVATE-TOKEN")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		writeJSON(w, http.StatusCreated, map[string]any{
			"ssh_url_to_repo": "git@gitlab.com:me/repo.git", "http_url_to_repo": "https://gitlab.com/me/repo.git", "visibility": "private",
		})
	}))
	defer ts.Close()
	redirectTo(t, ts)

	repo, err := CreateRepo(context.Background(), "secret", "repo", true)
	if err != nil {
		t.Fatal(err)
	}
	if gotToken != "secret" || gotBody["visibility"] != "private" || gotBody["path"] != "repo" {
		t.Errorf("token %q body %v", gotToken, gotBody)
	}
	if repo.SSHURL != "git@gitlab.com:me/repo.git" || repo.HTTPURL != "https://gitlab.com/me/repo.git" {
		t.Errorf("repo = %+v", repo)
	}
}

func TestCreateRepo_Taken(t *testing.T) {
	tests := []struct {
		name       string
		existing   map[string]any
		wantReuse  bool
		wantErrMsg string
	}{
		{name: "empty project with the same visibility is reused", existing: map[string]any{"ssh_url_to_repo": "git@gitlab.com:me/repo.git", "visibility": "private", "empty_repo": true}, wantReuse: true},
		{name: "project with commits is not reused", existing: map[string]any{"ssh_url_to_repo": "git@gitlab.com:me/repo.git", "visibility": "private", "empty_repo": false}, wantErrMsg: "path has already been taken"},
		{name: "public project is not reused for a private request", existing: map[string]any{"ssh_url_to_repo": "git@gitlab.com:me/repo.git", "visibility": "public", "empty_repo": true}, wantErrMsg: "has already been taken"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost:
					writeJSON(w, http.StatusBadRequest, map[string]any{"message": map[string][]string{"path": {"has already been taken"}, "name": {"has already been taken"}}})
				case r.URL.Path == "/api/v4/user":
					writeJSON(w, http.StatusOK, map[string]any{"username": "me"})
				case r.URL.EscapedPath() == "/api/v4/projects/me%2Frepo":
					writeJSON(w, http.StatusOK, tt.existing)
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL.EscapedPath())
				}
			}))
			defer ts.Close()
			redirectTo(t, ts)

			repo, err := CreateRepo(context.Background(), "secret", "repo", true)
			if tt.wantReuse {
				if err != nil || repo.SSHURL == "" {
					t.Errorf("repo = %+v, err = %v; want the existing project", repo, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErrMsg) {
				t.Errorf("err = %v, want it to mention %q", err, tt.wantErrMsg)
			}
		})
	}
}

func TestCreateRepo_UnauthorizedSkipsReuse(t *testing.T) {
	calls := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "401 Unauthorized"})
	}))
	defer ts.Close()
	redirectTo(t, ts)

	_, err := CreateRepo(context.Background(), "bad", "repo", false)
	if err == nil || !strings.Contains(err.Error(), "401 Unauthorized") || calls != 1 {
		t.Errorf("err = %v, calls = %d; want the auth error and no reuse lookup", err, calls)
	}
}

func TestFetchScopes(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/personal_access_tokens/self" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		writeJSON(w, http.StatusOK, map[string]any{"scopes": []string{"api", "read_user"}})
	}))
	defer ts.Close()
	redirectTo(t, ts)

	scopes, err := FetchScopes(context.Background(), "secret")
	if err != nil || strings.Join(scopes, ",") != "api,read_user" {
		t.Errorf("scopes = %v, err = %v", scopes, err)
	}
	if _, err := FetchScopes(context.Background(), ""); !errors.Is(err, ErrNoToken) {
		t.Errorf("err = %v, want ErrNoToken", err)
	}
}

func TestAPIMessage(t *testing.T) {
	tests := map[string]string{
		`{"message":"401 Unauthorized"}`:                                 "401 Unauthorized",
		`{"message":{"path":["is invalid"],"name":["can't be blank"]}}`:  "name can't be blank; path is invalid",
		`{"error":"insufficient_scope","error_description":"needs api"}`: "insufficient_scope",
		`not json`: "not json",
	}
	for in, want := range tests {
		if got := apiMessage([]byte(in)); got != want {
			t.Errorf("apiMessage(%s) = %q, want %q", in, got, want)
		}
	}
}
