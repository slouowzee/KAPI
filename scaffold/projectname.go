package scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/slouowzee/kapi/internal/registry"
)

const maxNpmNameLen = 214

var (
	npmNameRe          = regexp.MustCompile(`^[a-z0-9][a-z0-9._~-]*$`)
	composerInvalidRe  = regexp.MustCompile(`[^a-z0-9]+`)
	composerSeparators = "-_."
)

// jsStagingDir returns where a JS initializer must create the project when
// the folder name is not a valid npm package name (e.g. "TP3"), or "" when
// the folder can be used as is. Initializers take the folder name as the
// package name and some (create-next-app) refuse an invalid one, so the
// project is created under a valid name and moved to targetDir afterwards.
func jsStagingDir(fw registry.Framework, targetDir string) string {
	if fw.Ecosystem != "js" {
		return ""
	}
	name := filepath.Base(targetDir)
	if len(name) <= maxNpmNameLen && npmNameRe.MatchString(name) {
		return ""
	}
	return filepath.Join(filepath.Dir(targetDir), composerPackageName(name))
}

// stagingConflict reports whether the staging folder is another existing
// folder. On case-insensitive disks "tp3" and "TP3" are the same folder.
func stagingConflict(staging, targetDir string) bool {
	s, err := os.Stat(staging)
	if err != nil {
		return false
	}
	t, err := os.Stat(targetDir)
	return err != nil || !os.SameFile(s, t)
}

// moveStep moves the staged project to its folder.
func moveStep(staging, targetDir string) Step {
	return Step{
		Label: "mv " + filepath.Base(staging) + " " + filepath.Base(targetDir),
		Fn: func() error {
			src, err := os.Stat(staging)
			if err != nil {
				return err
			}
			// NOTE: an empty folder picked beforehand blocks the rename; on
			// case-insensitive disks it is the staging folder itself.
			if dst, err := os.Stat(targetDir); err == nil && !os.SameFile(src, dst) {
				if err := os.Remove(targetDir); err != nil {
					return fmt.Errorf("replace %s: %w", targetDir, err)
				}
			}
			return os.Rename(staging, targetDir)
		},
	}
}

// composerPackageName turns a folder name into a valid composer package name
// part (lowercase alphanumerics separated by dashes), also a valid npm name.
func composerPackageName(name string) string {
	sanitized := composerInvalidRe.ReplaceAllString(strings.ToLower(name), "-")
	sanitized = strings.Trim(sanitized, composerSeparators)
	if sanitized == "" {
		return "app"
	}
	return sanitized
}
