package screens

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/config"
)

func TestSettings_MenuGroupsUserSettings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	view := NewSettings(80, 24).View()
	for _, want := range []string{
		"General", "Package manager", "Accounts", "GitHub token", "scopes:", "GitLab token",
		"Git", "Identity", "Commit signing", "Signing keys",
		"Saved data", "Frozen versions", "Favorites", "Presets",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("settings menu is missing %q:\n%s", want, view)
		}
	}
}

// stubGitGlobal replaces `git config --global` with an in-memory store.
func stubGitGlobal(t *testing.T, store map[string]string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	orig := gitGlobal
	gitGlobal = func(args ...string) (string, error) {
		switch {
		case len(args) == 2 && args[0] == "--unset":
			delete(store, args[1])
		case len(args) == 2:
			store[args[0]] = args[1]
		case len(args) == 1:
			return store[args[0]], nil
		}
		return "", nil
	}
	t.Cleanup(func() { gitGlobal = orig })
}

func TestSettings_EditGitIdentity(t *testing.T) {
	store := map[string]string{"user.name": "Old Name", "user.email": "old@example.com"}
	stubGitGlobal(t, store)

	m := NewSettings(80, 24)
	m, _ = m.Update(loadGitGlobalCmd()())
	m.menuCursor = settingsItemIdentity
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.IsInputMode() {
		t.Fatal("enter on Identity should open the identity input")
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("Ada Lovelace")})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter on the email field should save")
	}
	m, _ = m.Update(cmd())

	if store["user.name"] != "Ada Lovelace" {
		t.Errorf("user.name = %q", store["user.name"])
	}
	if _, ok := store["user.email"]; ok {
		t.Errorf("an empty email should unset user.email, got %q", store["user.email"])
	}
	if m.IsInputMode() || m.lastErr != nil || !strings.Contains(m.View(), "Ada Lovelace") {
		t.Errorf("should be back on the menu showing the new identity (err=%v)", m.lastErr)
	}
}

func TestSettings_RemoveSavedData(t *testing.T) {
	tests := []struct {
		name  string
		item  int
		check func(t *testing.T, cfg config.Config)
	}{
		{name: "frozen version", item: settingsItemFrozen, check: func(t *testing.T, cfg config.Config) {
			if got := cfg.FreezeVersionPackages["npm"]; len(got) != 1 || got[0].Name != "vue" {
				t.Errorf("frozen npm = %+v, want only vue left", got)
			}
		}},
		{name: "favorite", item: settingsItemFavorites, check: func(t *testing.T, cfg config.Config) {
			if _, ok := cfg.Favorites["laravel"]; ok || len(cfg.Favorites["nextjs"]) != 1 {
				t.Errorf("favorites = %+v, want laravel gone and nextjs kept", cfg.Favorites)
			}
		}},
		{name: "preset", item: settingsItemPresets, check: func(t *testing.T, cfg config.Config) {
			if _, ok := cfg.Presets["api"]; ok || len(cfg.Presets) != 1 {
				t.Errorf("presets = %+v, want api removed and web kept", cfg.Presets)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			err := config.Save(config.Config{
				FreezeVersionPackages: map[string][]config.FreezeVersionPackage{"npm": {{Name: "react", Version: "18.0.0"}, {Name: "vue", Version: "3.0.0"}}},
				Favorites: map[string][]config.FavoritePackage{
					"laravel": {{Name: "laravel/pint"}},
					"nextjs":  {{Name: "zod"}},
				},
				Presets: map[string]config.Preset{"api": {Framework: "laravel"}, "web": {Framework: "nextjs"}},
			})
			if err != nil {
				t.Fatal(err)
			}

			m := NewSettings(80, 24)
			m.menuCursor = tt.item
			m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			x := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")}
			m, cmd := m.Update(x)
			if cmd != nil || !strings.Contains(m.View(), "Press x again") {
				t.Fatal("a first x must only ask for confirmation")
			}
			m, cmd = m.Update(x)
			if cmd == nil {
				t.Fatal("a second x should remove the entry under the cursor")
			}
			m, _ = m.Update(cmd())
			if m.lastErr != nil {
				t.Fatalf("remove failed: %v", m.lastErr)
			}

			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			tt.check(t, cfg)
			if len(m.entries) != 1 {
				t.Errorf("list shows %d entries after removal, want 1", len(m.entries))
			}
		})
	}
}

func TestSigningFlow_BusyDetectionIgnoresKeys(t *testing.T) {
	m, _ := newSigningFlow("", "global", config.TokenScopes{}, true)
	updated, cmd := m.Update(gcKey("esc"))
	if updated.done() || cmd != nil {
		t.Errorf("keys must be ignored while detecting, got step=%v cmd=%v", updated.step, cmd)
	}
}

func TestSigningFlow_DisableOnlyWhenActiveInScope(t *testing.T) {
	tests := []struct {
		name    string
		flow    signingFlow
		wantCmd bool
	}{
		{name: "global on", flow: signingFlow{step: GITCFG_STEP_SIGNING_STATUS, scope: "global", signingGlobalActive: true}, wantCmd: true},
		{name: "global off, local on", flow: signingFlow{step: GITCFG_STEP_SIGNING_STATUS, scope: "global", signingLocalActive: true}, wantCmd: false},
		{name: "local on", flow: signingFlow{step: GITCFG_STEP_SIGNING_STATUS, scope: "local", signingLocalActive: true}, wantCmd: true},
	}
	for _, tt := range tests {
		updated, cmd := tt.flow.Update(gcKey("d"))
		if (cmd != nil) != tt.wantCmd {
			t.Errorf("%s: cmd != nil = %v, want %v (step %v)", tt.name, cmd != nil, tt.wantCmd, updated.step)
		}
	}
}
