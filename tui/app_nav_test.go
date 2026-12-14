package tui

import (
	"errors"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/ecosystem"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/packages"
	"github.com/slouowzee/kapi/internal/preset"
	"github.com/slouowzee/kapi/internal/registry"
	"github.com/slouowzee/kapi/internal/testutil"
	"github.com/slouowzee/kapi/tui/screens"
)

func key(k string) tea.KeyMsg {
	switch k {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

func send(t *testing.T, a App, msgs ...tea.Msg) (App, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, msg := range msgs {
		var model tea.Model
		model, cmd = a.Update(msg)
		a = model.(App)
	}
	return a, cmd
}

var laravel = registry.Framework{ID: "laravel", Name: "Laravel", Ecosystem: "php"}

// recapApp returns an app on the summary of a Laravel project with packages.
func recapApp(t *testing.T) App {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	a := App{
		width:             80,
		height:            24,
		selectedDir:       "/tmp/my-app",
		selectedEcosystem: ecosystem.ECOSYSTEM_PHP,
		selectedFramework: laravel,
		selectedGit:       screens.GitConfig{InitLocal: true, CI: "none"},
	}
	a.packages = screens.NewPackagesFromCart(80, 24, laravel, a.selectedDir, []packages.Package{{Name: "laravel/pint"}})
	a, _ = a.goToRecap()
	return a
}

// editSection moves the summary cursor from "Confirm" up to a section.
func editSection(t *testing.T, a App, ups int) App {
	t.Helper()
	for i := 0; i < ups; i++ {
		a, _ = send(t, a, key("up"))
	}
	a, _ = send(t, a, key("enter"))
	return a
}

func TestNav_EditFolderAndGoBackToSummary(t *testing.T) {
	a := recapApp(t)

	a = editSection(t, a, 5) // confirm -> extras -> git -> packages -> framework -> folder
	if a.screen != ScreenFolder || !a.editMode {
		t.Fatalf("screen=%v editMode=%v, want folder in edit mode", a.screen, a.editMode)
	}

	a, _ = send(t, a, key("esc"))
	if a.screen != ScreenRecap || a.editMode {
		t.Errorf("screen=%v editMode=%v, want back on the summary", a.screen, a.editMode)
	}
	if a.selectedDir != "/tmp/my-app" {
		t.Errorf("selectedDir = %q, want it unchanged", a.selectedDir)
	}
}

func TestNav_EditFramework(t *testing.T) {
	tests := []struct {
		name         string
		ecosystemKey []string
		wantScreen   Screen
		wantPackages int
	}{
		{name: "same framework keeps packages", ecosystemKey: []string{"enter"}, wantScreen: ScreenRecap, wantPackages: 1},
		{name: "other ecosystem resets packages", ecosystemKey: []string{"down", "enter"}, wantScreen: ScreenPackages, wantPackages: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := recapApp(t)
			a = editSection(t, a, 4)
			if a.screen != ScreenEcosystem {
				t.Fatalf("screen = %v, want ScreenEcosystem", a.screen)
			}
			for _, k := range tt.ecosystemKey {
				a, _ = send(t, a, key(k))
			}
			a, _ = send(t, a, a.framework.Init()())
			a, _ = send(t, a, key("enter"))
			if a.screen == ScreenFramework {
				a, _ = send(t, a, key("enter")) // NOTE: confirms the framework's options step.
			}

			if a.screen != tt.wantScreen {
				t.Errorf("screen = %v, want %v", a.screen, tt.wantScreen)
			}
			if got := len(a.selectedPackages); got != tt.wantPackages {
				t.Errorf("selected packages = %d, want %d", got, tt.wantPackages)
			}
		})
	}
}

func TestNav_CancelPackageEditRestoresCart(t *testing.T) {
	a := recapApp(t)
	a = editSection(t, a, 3)
	if a.screen != ScreenPackages {
		t.Fatalf("screen = %v, want ScreenPackages", a.screen)
	}

	a, _ = send(t, a, key(" "), key("esc"))

	if a.screen != ScreenRecap || len(a.selectedPackages) != 1 {
		t.Errorf("screen=%v packages=%d, want summary with the original cart", a.screen, len(a.selectedPackages))
	}
}

func TestNav_AbandonResetsSelections(t *testing.T) {
	a := recapApp(t)

	a, _ = send(t, a, key("down"), key("down"), key("enter"))
	if !a.recap.IsAbandonPending() {
		t.Fatal("abandon should ask for confirmation")
	}
	if _, cmd := send(t, a, key("q")); cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("q must not quit while the abandon confirmation is shown")
		}
	}
	a, _ = send(t, a, key("y"))

	if a.screen != ScreenWelcome || a.selectedDir != "" || a.selectedFramework.ID != "" || a.selectedPackages != nil || a.editMode {
		t.Errorf("state not reset after abandon: screen=%v dir=%q fw=%q", a.screen, a.selectedDir, a.selectedFramework.ID)
	}
}

func TestNav_ExtrasDoneRoutesByEcosystem(t *testing.T) {
	tests := []struct {
		name       string
		fw         registry.Framework
		wantScreen Screen
	}{
		{name: "php goes to summary", fw: laravel, wantScreen: ScreenRecap},
		{name: "js asks for a package manager", fw: registry.Framework{ID: "nextjs", Ecosystem: "js"}, wantScreen: ScreenPMSelect},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			a := App{width: 80, height: 24, selectedDir: "/tmp/my-app", selectedFramework: tt.fw, screen: ScreenGit}
			a.git = screens.Git(80, 24, a.selectedDir, screens.GitConfig{InitLocal: true, CI: "none"})

			a, _ = send(t, a, key("enter"))
			if a.screen != ScreenExtras {
				t.Fatalf("screen = %v, want the extra files after git", a.screen)
			}
			a, _ = send(t, a, key("right"), key("enter")) // MIT license

			if a.screen != tt.wantScreen || a.selectedExtras.License != "mit" {
				t.Errorf("screen = %v license = %q, want %v with MIT", a.screen, a.selectedExtras.License, tt.wantScreen)
			}
		})
	}
}

func TestNav_PMSelectBackReturnsToExtras(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := App{width: 80, height: 24, selectedFramework: registry.Framework{ID: "nextjs", Ecosystem: "js"}, defaultPM: packagemanager.Bun}
	a, _ = a.goToPMSelect()

	a, _ = send(t, a, key("esc"))

	if a.screen != ScreenExtras {
		t.Errorf("screen = %v, want ScreenExtras", a.screen)
	}
	a, _ = send(t, a, key("esc"))
	if a.screen != ScreenGit {
		t.Errorf("screen = %v, want ScreenGit after the extra files", a.screen)
	}
}

func TestNav_EditExtrasFromSummary(t *testing.T) {
	a := recapApp(t)
	a = editSection(t, a, 1)
	if a.screen != ScreenExtras || !a.editMode {
		t.Fatalf("screen=%v editMode=%v, want the extra files in edit mode", a.screen, a.editMode)
	}
	a, _ = send(t, a, key("down"), key("right"), key("enter")) // Dependabot
	if a.screen != ScreenRecap || a.selectedExtras.Updates != "dependabot" {
		t.Errorf("screen=%v updates=%q, want the summary with Dependabot", a.screen, a.selectedExtras.Updates)
	}
}

func TestNav_QuitKey(t *testing.T) {
	tests := []struct {
		name     string
		app      func(t *testing.T) App
		wantQuit bool
	}{
		{name: "welcome quits", app: func(t *testing.T) App {
			return App{screen: ScreenWelcome, welcome: screens.NewWelcome(80, 24)}
		}, wantQuit: true},
		{name: "folder path input keeps typing", app: func(t *testing.T) App {
			return App{screen: ScreenFolder, folder: screens.Folder(80, 24, "/tmp")}
		}, wantQuit: false},
		{name: "summary preset name input keeps typing", app: func(t *testing.T) App {
			a := recapApp(t)
			a, _ = send(t, a, key("down"), key("enter"))
			return a
		}, wantQuit: false},
		{name: "settings token input keeps typing", app: func(t *testing.T) App {
			t.Setenv("HOME", t.TempDir())
			a := App{screen: ScreenSettings, settings: screens.NewSettings(80, 24)}
			a, _ = send(t, a, key("down"), key("enter"))
			return a
		}, wantQuit: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, cmd := send(t, tt.app(t), key("q"))
			quit := false
			if cmd != nil {
				_, quit = cmd().(tea.QuitMsg)
			}
			if quit != tt.wantQuit {
				t.Errorf("quit = %v, want %v", quit, tt.wantQuit)
			}
		})
	}
}

func TestNav_PresetFlow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	err := preset.Save("api", config.Preset{
		Framework:      "express",
		PackageManager: "pnpm",
		Packages:       []config.PresetPackage{{Name: "zod", Version: "3.23.0"}},
		Git:            config.PresetGit{Init: true, InitialCommit: true},
	})
	if err != nil {
		t.Fatal(err)
	}

	a := App{width: 80, height: 24, screen: ScreenPresetSelect, presets: screens.NewPresetSelect(80, 24)}
	a, _ = send(t, a, key("enter"))
	if a.screen != ScreenFolder || a.pendingPreset != "api" {
		t.Fatalf("screen=%v pending=%q, want folder with the preset pending", a.screen, a.pendingPreset)
	}

	a, _ = send(t, a, key("esc"))
	if a.screen != ScreenPresetSelect || a.pendingPreset != "" {
		t.Fatalf("screen=%v pending=%q, want back on the presets", a.screen, a.pendingPreset)
	}

	a, _ = send(t, a, key("enter"))
	dir := filepath.Join(t.TempDir(), "app")
	a.folder = screens.Folder(80, 24, dir)
	a, _ = send(t, a, key("enter"))
	if a.screen != ScreenRecap {
		t.Fatalf("screen = %v, want the summary", a.screen)
	}
	if a.selectedFramework.ID != "express" || a.selectedEcosystem != ecosystem.ECOSYSTEM_JS || a.selectedPM != packagemanager.PNPM {
		t.Errorf("framework=%q eco=%v pm=%v", a.selectedFramework.ID, a.selectedEcosystem, a.selectedPM)
	}
	if len(a.selectedPackages) != 1 || a.selectedPackages[0].PinnedVersion != "3.23.0" {
		t.Errorf("packages = %+v", a.selectedPackages)
	}
	if !a.selectedGit.InitLocal || !a.selectedGit.InitialCommit || a.pendingPreset != "" {
		t.Errorf("git = %+v pending = %q", a.selectedGit, a.pendingPreset)
	}
}

func TestNav_PresetWithoutPMAsksForIt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := preset.Save("bare", config.Preset{Framework: "express"}); err != nil {
		t.Fatal(err)
	}
	a := App{width: 80, height: 24, selectedDir: filepath.Join(t.TempDir(), "app")}
	a, _ = a.applyPreset("bare")
	if a.screen != ScreenPMSelect {
		t.Errorf("screen = %v, want the package manager screen", a.screen)
	}
}

func TestNav_PinnedPackageManagerSkipsChoice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	elysia := registry.Framework{ID: "elysia", Ecosystem: "js", PackageManager: "bun"}
	a := App{width: 80, height: 24, selectedDir: "/tmp/my-api", selectedFramework: elysia, selectedPM: packagemanager.NPM}
	a, _ = a.goToExtras()
	a, _ = send(t, a, key("enter"))
	if a.screen != ScreenRecap || a.selectedPM != packagemanager.Bun {
		t.Errorf("screen = %v pm = %v, want the summary with Bun", a.screen, a.selectedPM)
	}
}

func TestNav_EscWalksBackFromSummary(t *testing.T) {
	a := recapApp(t)
	for _, want := range []Screen{ScreenExtras, ScreenGit, ScreenPackages, ScreenFramework} {
		a, _ = send(t, a, key("esc"))
		if a.screen != want || a.editMode {
			t.Fatalf("screen=%v editMode=%v, want %v outside edit mode", a.screen, a.editMode, want)
		}
	}
}

func TestNav_EscFromJsSummaryGoesToPackageManager(t *testing.T) {
	a := recapApp(t)
	a.selectedFramework = registry.Framework{ID: "nextjs", Ecosystem: "js"}
	a.selectedPM = packagemanager.NPM
	a, _ = a.goToRecap()
	a, _ = send(t, a, key("esc"))
	if a.screen != ScreenPMSelect || a.editMode {
		t.Fatalf("screen=%v editMode=%v, want the package manager screen", a.screen, a.editMode)
	}
	a, _ = send(t, a, key("esc"))
	if a.screen != ScreenExtras {
		t.Errorf("screen = %v, want extras", a.screen)
	}
}

func TestNav_EscFromPresetSummaryGoesToFolder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := preset.Save("lara", config.Preset{Framework: "laravel"}); err != nil {
		t.Fatal(err)
	}
	a := App{width: 80, height: 24, selectedDir: filepath.Join(t.TempDir(), "app")}
	a, _ = a.applyPreset("lara")
	a, _ = send(t, a, key("esc"))
	if a.screen != ScreenFolder || a.pendingPreset != "lara" {
		t.Fatalf("screen = %v pending = %q, want the folder with the preset pending", a.screen, a.pendingPreset)
	}
	a, _ = send(t, a, key("esc"))
	if a.screen != ScreenPresetSelect {
		t.Errorf("screen = %v, want the preset list", a.screen)
	}
}

func TestNav_CurrentProjectFromWelcome(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	orig := http.DefaultTransport
	http.DefaultTransport = testutil.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	})
	t.Cleanup(func() { http.DefaultTransport = orig })

	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	t.Chdir(dir)

	a := App{screen: ScreenWelcome, welcome: screens.NewWelcome(80, 24)}
	for _, cmd := range a.welcome.Init()().(tea.BatchMsg) {
		a, _ = send(t, a, cmd())
	}
	// The first key skips the logo animation; the menu then reads
	// "Start a new project", "Current project", "Settings".
	a, _ = send(t, a, key("down"), key("down"), key("enter"))
	if a.screen != ScreenGitConfig || !strings.Contains(a.gitConfig.View(), "Current project") {
		t.Fatalf("screen = %v, want the Current project screen", a.screen)
	}

	a, _ = send(t, a, a.gitConfig.Init()().(tea.BatchMsg)[0]())
	a, _ = send(t, a, key("esc"))
	if a.screen != ScreenWelcome {
		t.Errorf("screen = %v, want esc to return to the welcome menu", a.screen)
	}
}
