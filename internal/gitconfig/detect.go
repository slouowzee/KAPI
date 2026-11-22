package gitconfig

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Detect reports whether dir, or its closest existing parent, is inside a
// git work tree, and the URL of its origin remote if it has one.
func Detect(dir string) (hasGit bool, remoteURL string) {
	dir = existingAncestor(dir)
	check := exec.Command("git", "rev-parse", "--is-inside-work-tree")
	check.Dir = dir
	out, err := check.Output()
	if err != nil || strings.TrimSpace(string(out)) != "true" {
		return false, ""
	}
	remote := exec.Command("git", "remote", "get-url", "origin")
	remote.Dir = dir
	if out, err := remote.Output(); err == nil {
		remoteURL = strings.TrimSpace(string(out))
	}
	return true, remoteURL
}

// InferRemoteHost classifies a remote URL as "github", "gitlab" or "custom".
func InferRemoteHost(url string) string {
	lower := strings.ToLower(url)
	if strings.Contains(lower, "github.com") {
		return "github"
	}
	if strings.Contains(lower, "gitlab.com") {
		return "gitlab"
	}
	return "custom"
}

func existingAncestor(dir string) string {
	for {
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}
