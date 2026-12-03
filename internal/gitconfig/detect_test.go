package gitconfig

import "testing"

func TestInferRemoteHost_GitHub(t *testing.T) {
	cases := []string{
		"https://github.com/user/repo.git",
		"git@github.com:user/repo.git",
		"HTTPS://GITHUB.COM/user/repo",
	}
	for _, url := range cases {
		if got := InferRemoteHost(url); got != "github" {
			t.Errorf("InferRemoteHost(%q) = %q, want github", url, got)
		}
	}
}

func TestInferRemoteHost_GitLab(t *testing.T) {
	cases := []string{
		"https://gitlab.com/user/repo.git",
		"git@gitlab.com:user/repo.git",
	}
	for _, url := range cases {
		if got := InferRemoteHost(url); got != "gitlab" {
			t.Errorf("InferRemoteHost(%q) = %q, want gitlab", url, got)
		}
	}
}

func TestInferRemoteHost_Custom(t *testing.T) {
	cases := []string{
		"https://bitbucket.org/user/repo.git",
		"git@mygit.internal:user/repo.git",
		"",
	}
	for _, url := range cases {
		if got := InferRemoteHost(url); got != "custom" {
			t.Errorf("InferRemoteHost(%q) = %q, want custom", url, got)
		}
	}
}
