package screens

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/extras"
)

func TestBuildGitCfgMenu_ProjectActions(t *testing.T) {
	got := buildGitCfgMenu("")
	want := []string{"Add remote URL", "Prepare collaborative setup", "Generate CI/CD workflows", "Commit signing (this repository)", "Project files", "Back"}
	if !slices.Equal(got, want) {
		t.Errorf("menu = %v, want %v", got, want)
	}
}

func TestExtraPaths_CoverEveryExtra(t *testing.T) {
	for _, f := range extras.Files {
		if len(extraPaths[f.Name]) == 0 {
			t.Errorf("extraPaths has no files for %q", f.Name)
		}
	}
}

func TestProjectFiles_SkipsExistingFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SECURITY.md"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := newMenuModel(config.TokenScopes{})
	m.dir = dir
	m.menuCursor = GITCFG_ACTION_FILES
	m, _ = gcSend(m, "enter")
	if m.step != GITCFG_STEP_FILES || !strings.Contains(m.View(), "exists") {
		t.Fatalf("step = %v, want the project files list marking SECURITY.md as existing", m.step)
	}

	// Rows: license, updates, readme, gitattributes, security, coc…
	m, _ = gcSend(m, "down", "down", "down", "down", " ", "down", " ", "enter")
	if m.step != GITCFG_STEP_FILES_CONFIRM || !slices.Equal(m.filesConflicts, []string{"SECURITY.md"}) {
		t.Fatalf("step = %v conflicts = %v, want to be asked about SECURITY.md", m.step, m.filesConflicts)
	}

	m, cmd := gcSend(m, "enter") // "Skip them"
	if m.step != GITCFG_STEP_EXECUTING || cmd == nil {
		t.Fatalf("step = %v, want the files written", m.step)
	}
	m, _ = m.Update(cmd())
	if m.lastErr != nil {
		t.Fatalf("write failed: %v", m.lastErr)
	}

	if got, _ := os.ReadFile(filepath.Join(dir, "SECURITY.md")); string(got) != "keep" {
		t.Errorf("SECURITY.md was overwritten: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "CODE_OF_CONDUCT.md")); err != nil {
		t.Errorf("CODE_OF_CONDUCT.md not written: %v", err)
	}
}

func TestSplitExisting_OverwriteKeepsSelection(t *testing.T) {
	existing := map[string][]string{"license": {"LICENSE"}, "readme": {"README.md"}}
	ex := extras.Extras{License: extras.LICENSE_MIT, Readme: true, Security: true}
	kept, clashes := splitExisting(ex, existing)
	if kept.License != "" || kept.Readme || !kept.Security {
		t.Errorf("kept = %+v, want the license and README off, SECURITY.md kept", kept)
	}
	if !slices.Equal(clashes, []string{"LICENSE"}) {
		t.Errorf("clashes = %v, want only LICENSE (README is never overwritten)", clashes)
	}
}
