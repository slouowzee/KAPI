package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/ecosystem"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/packages"
	"github.com/slouowzee/kapi/internal/preset"
	"github.com/slouowzee/kapi/internal/registry"
	"github.com/slouowzee/kapi/scaffold"
	"github.com/slouowzee/kapi/tui/screens"
)

type Screen int

const (
	ScreenWelcome Screen = iota
	ScreenFolder
	ScreenEcosystem
	ScreenFramework
	ScreenPackages
	ScreenGit
	ScreenPMSelect
	ScreenRecap
	ScreenGitConfig
	ScreenSettings
	ScreenExec
	ScreenUpdateInfo
	ScreenPresetSelect
	ScreenExtras
)

type App struct {
	screen    Screen
	width     int
	height    int
	welcome   screens.WelcomeModel
	folder    screens.FolderModel
	ecosystem screens.EcosystemModel
	framework screens.FrameworkModel
	packages  screens.PackagesModel
	git       screens.GitModel
	pmSelect  screens.PMSelectModel
	recap     screens.RecapModel
	gitConfig screens.GitConfigModel
	settings  screens.SettingsModel
	exec      screens.ExecModel
	update    screens.UpdateInfoModel
	presets   screens.PresetSelectModel
	extras    screens.ExtrasModel

	selectedDir       string
	selectedEcosystem ecosystem.Ecosystem
	selectedFramework registry.Framework
	selectedPackages  []packages.Package
	selectedPM        packagemanager.PM
	selectedGit       screens.GitConfig
	selectedExtras    extras.Extras

	// defaultPM is the package manager saved in the config; it preselects the
	// package manager screen whenever no choice has been made yet.
	defaultPM packagemanager.PM

	// configErr is reported once the TUI has exited: anything printed before
	// is hidden by the alternate screen.
	configErr error

	cdDir      string
	browseMode bool
	editMode   bool

	// pendingPreset is the preset to apply once the directory is chosen.
	pendingPreset string
	// appliedPreset is the preset that filled the summary: it skipped the
	// wizard screens, so esc on the summary goes back to the folder.
	appliedPreset string
}

func New() App {
	cfg, err := config.Load()
	defaultPM := packagemanager.Parse(cfg.PackageManager)
	return App{
		screen:     ScreenWelcome,
		welcome:    screens.NewWelcome(0, 0),
		selectedPM: defaultPM,
		defaultPM:  defaultPM,
		configErr:  err,
	}
}

func (a App) Init() tea.Cmd {
	return a.welcome.Init()
}

func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		switch a.screen {
		case ScreenWelcome:
			a.welcome.SetSize(msg.Width, msg.Height)
		case ScreenFolder:
			a.folder.SetSize(msg.Width, msg.Height)
		case ScreenEcosystem:
			a.ecosystem.SetSize(msg.Width, msg.Height)
		case ScreenFramework:
			a.framework.SetSize(msg.Width, msg.Height)
		case ScreenPackages:
			a.packages.SetSize(msg.Width, msg.Height)
		case ScreenGit:
			a.git.SetSize(msg.Width, msg.Height)
		case ScreenPMSelect:
			a.pmSelect.SetSize(msg.Width, msg.Height)
		case ScreenRecap:
			a.recap.SetSize(msg.Width, msg.Height)
		case ScreenGitConfig:
			a.gitConfig.SetSize(msg.Width, msg.Height)
		case ScreenSettings:
			a.settings.SetSize(msg.Width, msg.Height)
		case ScreenExec:
			a.exec.SetSize(msg.Width, msg.Height)
		case ScreenUpdateInfo:
			a.update.SetSize(msg.Width, msg.Height)
		case ScreenPresetSelect:
			a.presets.SetSize(msg.Width, msg.Height)
		case ScreenExtras:
			a.extras.SetSize(msg.Width, msg.Height)
		}

	case tea.KeyMsg:
		// NOTE: while scaffolding, ctrl+c asks for confirmation and q is ignored
		// so that running commands are stopped and cleaned up properly.
		if a.screen == ScreenExec && a.exec.IsBusy() {
			break
		}
		switch msg.String() {
		case "ctrl+c":
			return a, tea.Quit
		case "q":
			if a.screen == ScreenFolder && a.folder.IsInputMode() {
				break
			}
			if a.screen == ScreenGit && a.git.IsInputMode() {
				break
			}
			if a.screen == ScreenGitConfig && a.gitConfig.IsInputMode() {
				break
			}
			if a.screen == ScreenSettings && a.settings.IsInputMode() {
				break
			}
			if a.screen == ScreenFramework || a.screen == ScreenPackages {
				break
			}
			if a.screen == ScreenPMSelect {
				break
			}
			if a.screen == ScreenRecap && (a.recap.IsAbandonPending() || a.recap.IsInputMode()) {
				break
			}
			return a, tea.Quit
		}
	}

	switch a.screen {
	case ScreenWelcome:
		updated, cmd := a.welcome.Update(msg)
		a.welcome = updated

		if updated.IsNewProjectSelected() {
			a.welcome.ConsumeEnter()
			a.appliedPreset = ""
			a.screen = ScreenFolder
			a.folder = screens.Folder(a.width, a.height, "")
			return a, a.folder.Init()
		}
		if updated.IsPresetSelected() {
			a.welcome.ConsumeEnter()
			a.screen = ScreenPresetSelect
			a.presets = screens.NewPresetSelect(a.width, a.height)
			return a, a.presets.Init()
		}
		if updated.IsGitConfigSelected() {
			a.welcome.ConsumeEnter()
			a.screen = ScreenGitConfig
			a.gitConfig = screens.NewGitConfig(a.width, a.height, updated.WorkDir())
			return a, a.gitConfig.Init()
		}
		if updated.IsSettingsSelected() {
			a.welcome.ConsumeEnter()
			a.screen = ScreenSettings
			a.settings = screens.NewSettings(a.width, a.height)
			return a, a.settings.Init()
		}
		if updated.IsBrowsePackagesSelected() {
			a.welcome.ConsumeEnter()
			a.selectedDir = updated.WorkDir()
			a.browseMode = true
			// NOTE: a project using both composer and npm (e.g. Laravel + Vite)
			// lets the user pick which registry to browse.
			if updated.Ecosystem() == ecosystem.ECOSYSTEM_BOTH {
				a.screen = ScreenEcosystem
				a.ecosystem = screens.NewEcosystem(a.width, a.height, a.selectedDir)
				return a, a.ecosystem.Init()
			}
			return a.startBrowse(updated.Ecosystem())
		}
		if updated.IsUpdateSelected() {
			a.welcome.ConsumeEnter()
			latest := updated.LatestVersion()
			if latest == "" {
				latest = "latest"
			}
			a.screen = ScreenUpdateInfo
			a.update = screens.NewUpdateInfo(a.width, a.height, latest)
			return a, a.update.Init()
		}
		return a, cmd

	case ScreenFolder:
		updated, cmd := a.folder.Update(msg)
		a.folder = updated

		if updated.IsBack() {
			a.folder.ConsumeBack()
			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			if a.pendingPreset != "" {
				a.pendingPreset = ""
				a.screen = ScreenPresetSelect
				return a, nil
			}
			a.screen = ScreenWelcome
			return a, nil
		}
		if updated.Done() {
			a.folder.ConsumeDone()
			a.selectedDir = updated.SelectedDir()
			if a.pendingPreset != "" {
				name := a.pendingPreset
				a.pendingPreset = ""
				return a.applyPreset(name)
			}
			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			a.screen = ScreenEcosystem
			a.ecosystem = screens.NewEcosystem(a.width, a.height, a.selectedDir)
			return a, a.ecosystem.Init()
		}
		return a, cmd

	case ScreenEcosystem:
		updated, cmd := a.ecosystem.Update(msg)
		a.ecosystem = updated

		if updated.IsBack() {
			a.ecosystem.ConsumeBack()
			if a.browseMode {
				a.browseMode = false
				a.screen = ScreenWelcome
				return a, nil
			}
			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			a.screen = ScreenFolder
			return a, nil
		}
		if updated.Done() {
			a.ecosystem.ConsumeDone()
			if a.browseMode {
				return a.startBrowse(updated.SelectedEcosystem())
			}
			newEco := updated.SelectedEcosystem()
			if a.editMode && newEco != a.selectedEcosystem {
				a.selectedPackages = nil
				a.selectedPM = packagemanager.None
			}
			a.selectedEcosystem = newEco
			a.screen = ScreenFramework
			a.framework = screens.NewFramework(a.width, a.height, a.selectedEcosystem, a.selectedDir)
			return a, a.framework.Init()
		}
		return a, cmd

	case ScreenFramework:
		updated, cmd := a.framework.Update(msg)
		a.framework = updated

		if updated.IsBack() {
			a.framework.ConsumeBack()
			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			a.screen = ScreenEcosystem
			return a, nil
		}
		if updated.Done() {
			a.framework.ConsumeDone()
			newFW := updated.SelectedFramework()
			frameworkChanged := newFW.ID != a.selectedFramework.ID
			if a.editMode && frameworkChanged {
				a.selectedPackages = nil
				if newFW.Ecosystem != a.selectedFramework.Ecosystem {
					a.selectedPM = packagemanager.None
				}
			}
			a.selectedFramework = newFW
			if a.editMode && !frameworkChanged {
				a.editMode = false
				return a.goToRecap()
			}
			a.screen = ScreenPackages
			a.packages = screens.NewPackages(a.width, a.height, a.selectedFramework, a.selectedDir)
			return a, a.packages.Init()
		}
		return a, cmd

	case ScreenPackages:
		updated, cmd := a.packages.Update(msg)
		a.packages = updated

		if updated.IsBackCancelled() {
			a.packages.ConsumeBackCancelled()
			a.selectedPackages = updated.SavedPackages()
			// NOTE: a cart restored outside edit mode (walking back from the
			// summary) keeps going back instead of returning to the summary.
			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			a.screen = ScreenFramework
			return a, nil
		}
		if updated.IsBack() {
			a.packages.ConsumeBack()
			if a.browseMode {
				a.browseMode = false
				a.screen = ScreenWelcome
				return a, nil
			}
			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			a.screen = ScreenFramework
			return a, nil
		}
		if updated.Done() {
			a.packages.ConsumeDone()
			if a.browseMode {
				return a.installBrowsedPackages()
			}
			a.selectedPackages = a.packages.SelectedPackages()
			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			a.screen = ScreenGit
			a.git = screens.Git(a.width, a.height, a.selectedDir, screens.GitConfig{})
			return a, a.git.Init()
		}
		return a, cmd

	case ScreenGit:
		updated, cmd := a.git.Update(msg)
		a.git = updated

		if updated.IsBack() {
			a.git.ConsumeBack()
			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			a.screen = ScreenPackages
			return a, nil
		}
		if updated.Done() {
			a.git.ConsumeDone()
			a.selectedGit = updated.Config()
			a.selectedPackages = a.packages.SelectedPackages()

			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			return a.goToExtras()
		}
		return a, cmd

	case ScreenExtras:
		updated, cmd := a.extras.Update(msg)
		a.extras = updated

		if updated.IsBack() {
			a.extras.ConsumeBack()
			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			a.screen = ScreenGit
			return a, nil
		}
		if updated.Done() {
			a.extras.ConsumeDone()
			a.selectedExtras = updated.Extras()
			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			if a.selectedFramework.Ecosystem == "js" && a.selectedFramework.PackageManager == "" {
				return a.goToPMSelect()
			}
			return a.goToRecap()
		}
		return a, cmd

	case ScreenPMSelect:
		updated, cmd := a.pmSelect.Update(msg)
		a.pmSelect = updated

		if updated.IsBack() {
			a.pmSelect.ConsumeBack()
			if a.editMode {
				a.editMode = false
				return a.goToRecap()
			}
			a.screen = ScreenExtras
			return a, nil
		}
		if updated.Done() {
			a.pmSelect.ConsumeDone()
			a.selectedPM = updated.SelectedPM()
			a.editMode = false
			return a.goToRecap()
		}
		return a, cmd

	case ScreenRecap:
		updated, cmd := a.recap.Update(msg)
		a.recap = updated

		if updated.IsAbandoned() {
			a.recap.ConsumeAbandon()
			a.selectedDir = ""
			a.selectedEcosystem = 0
			a.selectedFramework = registry.Framework{}
			a.selectedPackages = nil
			a.selectedPM = packagemanager.None
			a.selectedGit = screens.GitConfig{}
			a.selectedExtras = extras.Extras{}
			a.editMode = false
			a.appliedPreset = ""
			a.screen = ScreenWelcome
			a.welcome = screens.NewWelcome(a.width, a.height)
			return a, a.welcome.Init()
		}
		if updated.IsBack() {
			a.recap.ConsumeBack()
			// NOTE: esc walks the wizard back; editing a section from esc made
			// that screen's own esc return here, looping between the two.
			if updated.BackSection() == screens.RECAP_SECTION_PREVIOUS {
				if a.appliedPreset != "" {
					a.pendingPreset, a.appliedPreset = a.appliedPreset, ""
					a.screen = ScreenFolder
					a.folder = screens.Folder(a.width, a.height, a.selectedDir)
					return a, a.folder.Init()
				}
				if a.selectedFramework.Ecosystem == "js" && a.selectedFramework.PackageManager == "" {
					return a.goToPMSelect()
				}
				return a.goToExtras()
			}
			a.editMode = true
			switch updated.BackSection() {
			case screens.RECAP_SECTION_FOLDER:
				a.folder = screens.Folder(a.width, a.height, a.selectedDir)
				a.screen = ScreenFolder
			case screens.RECAP_SECTION_FRAMEWORK:
				a.ecosystem = screens.NewEcosystem(a.width, a.height, a.selectedDir)
				a.screen = ScreenEcosystem
			case screens.RECAP_SECTION_PACKAGES:
				a.packages = screens.NewPackagesFromCart(a.width, a.height, a.selectedFramework, a.selectedDir, a.selectedPackages)
				a.screen = ScreenPackages
				return a, a.packages.Init()
			case screens.RECAP_SECTION_GIT:
				a.git = screens.Git(a.width, a.height, a.selectedDir, a.selectedGit)
				a.screen = ScreenGit
			case screens.RECAP_SECTION_EXTRAS:
				return a.goToExtras()
			case screens.RECAP_SECTION_PM:
				if a.selectedFramework.Ecosystem == "js" {
					return a.goToPMSelect()
				} else {
					a.git = screens.Git(a.width, a.height, a.selectedDir, a.selectedGit)
					a.screen = ScreenGit
				}
			}
			return a, nil
		}
		if updated.Done() {
			a.recap.ConsumeDone()
			steps := scaffold.Plan(a.selectedDir, a.selectedFramework, a.selectedPackages, a.selectedGit, a.selectedPM, a.selectedExtras)
			a.screen = ScreenExec
			a.exec = screens.NewExec(a.width, a.height, toExecSteps(steps), a.selectedDir)
			return a, a.exec.Init()
		}
		return a, cmd

	case ScreenGitConfig:
		updated, cmd := a.gitConfig.Update(msg)
		a.gitConfig = updated

		if updated.IsBack() {
			a.gitConfig.ConsumeBack()
			a.screen = ScreenWelcome
			return a, nil
		}
		return a, cmd

	case ScreenSettings:
		updated, cmd := a.settings.Update(msg)
		a.settings = updated

		if updated.IsBack() {
			a.settings.ConsumeBack()
			if updated.CurrentPM() != packagemanager.None {
				a.selectedPM = updated.CurrentPM()
				a.defaultPM = updated.CurrentPM()
			}
			a.screen = ScreenWelcome
			return a, nil
		}
		return a, cmd

	case ScreenExec:
		updated, cmd := a.exec.Update(msg)
		a.exec = updated

		if updated.ShouldReturnToRecap() {
			a.exec.ConsumeReturnToRecap()
			if a.browseMode {
				a.screen = ScreenPackages
				return a, nil
			}
			return a.goToRecap()
		}
		if updated.Done() {
			if updated.HasErr() {
				return a, cmd
			}
			if a.browseMode {
				a.browseMode = false
				a.screen = ScreenWelcome
				a.welcome = screens.NewWelcome(a.width, a.height)
				return a, a.welcome.Init()
			}
			if updated.CdRequested() {
				a.cdDir = a.selectedDir
			}
			return a, tea.Quit
		}
		return a, cmd

	case ScreenPresetSelect:
		updated, cmd := a.presets.Update(msg)
		a.presets = updated

		if updated.IsBack() {
			a.presets.ConsumeBack()
			a.screen = ScreenWelcome
			return a, nil
		}
		if updated.Done() {
			a.presets.ConsumeDone()
			a.pendingPreset = updated.Selected()
			a.screen = ScreenFolder
			a.folder = screens.Folder(a.width, a.height, "")
			return a, a.folder.Init()
		}
		return a, cmd

	case ScreenUpdateInfo:
		updated, cmd := a.update.Update(msg)
		a.update = updated

		if updated.IsDone() {
			a.update.ConsumeDone()
			a.screen = ScreenWelcome
			return a, nil
		}
		return a, cmd
	}

	return a, nil
}

func (a App) View() string {
	switch a.screen {
	case ScreenWelcome:
		return a.welcome.View()
	case ScreenFolder:
		return a.folder.View()
	case ScreenEcosystem:
		return a.ecosystem.View()
	case ScreenFramework:
		return a.framework.View()
	case ScreenPackages:
		return a.packages.View()
	case ScreenGit:
		return a.git.View()
	case ScreenPMSelect:
		return a.pmSelect.View()
	case ScreenRecap:
		return a.recap.View()
	case ScreenGitConfig:
		return a.gitConfig.View()
	case ScreenSettings:
		return a.settings.View()
	case ScreenExec:
		return a.exec.View()
	case ScreenUpdateInfo:
		return a.update.View()
	case ScreenPresetSelect:
		return a.presets.View()
	case ScreenExtras:
		return a.extras.View()
	}
	return ""
}

func (a App) goToPMSelect() (App, tea.Cmd) {
	preselected := a.selectedPM
	if preselected == packagemanager.None {
		preselected = a.defaultPM
	}
	a.screen = ScreenPMSelect
	a.pmSelect = screens.NewPMSelect(a.width, a.height, preselected)
	return a, a.pmSelect.Init()
}

func (a App) goToExtras() (App, tea.Cmd) {
	a.screen = ScreenExtras
	a.extras = screens.NewExtras(a.width, a.height, a.selectedFramework, a.selectedExtras)
	return a, a.extras.Init()
}

func (a App) goToRecap() (App, tea.Cmd) {
	a.selectedPackages = a.packages.SelectedPackages()
	if a.selectedFramework.PackageManager != "" {
		a.selectedPM = packagemanager.Parse(a.selectedFramework.PackageManager)
	}
	// NOTE: switching to a JS framework from the summary resets the package
	// manager, which must be chosen again before scaffolding.
	if a.selectedFramework.Ecosystem == "js" && a.selectedPM == packagemanager.None {
		return a.goToPMSelect()
	}
	a.screen = ScreenRecap
	a.recap = screens.NewRecap(a.width, a.height, screens.RecapSummary{
		Dir:       a.selectedDir,
		Framework: a.selectedFramework,
		Pkgs:      a.selectedPackages,
		GitCfg:    a.selectedGit,
		PM:        a.selectedPM,
		Extras:    a.selectedExtras,
	})
	return a, a.recap.Init()
}

// applyPreset fills every wizard choice from a saved preset and opens the
// summary, where each one can still be edited.
func (a App) applyPreset(name string) (App, tea.Cmd) {
	cfg, _ := config.Load()
	p, ok := cfg.Presets[name]
	s, err := preset.Resolve(p, a.selectedDir)
	if !ok || err != nil {
		// NOTE: the preset vanished or its framework is gone since it was
		// picked: fall back to the regular wizard.
		a.screen = ScreenEcosystem
		a.ecosystem = screens.NewEcosystem(a.width, a.height, a.selectedDir)
		return a, a.ecosystem.Init()
	}
	a.selectedEcosystem = ecosystem.ECOSYSTEM_PHP
	if s.Framework.Ecosystem == "js" {
		a.selectedEcosystem = ecosystem.ECOSYSTEM_JS
	}
	a.selectedFramework = s.Framework
	a.selectedPackages = s.Packages
	a.selectedGit = s.Git
	a.selectedPM = s.PM
	a.selectedExtras = s.Extras
	// NOTE: goToRecap reads the cart back from the packages screen.
	a.packages = screens.NewPackagesFromCart(a.width, a.height, s.Framework, a.selectedDir, s.Packages)
	a.appliedPreset = name
	return a.goToRecap()
}

func (a App) FinalDir() string { return a.cdDir }

func (a App) ConfigError() error { return a.configErr }

func (a App) startBrowse(eco ecosystem.Ecosystem) (App, tea.Cmd) {
	fw := browseFallbackFramework(eco)
	// NOTE: using the real framework keeps its favorites and suggestions.
	if detected, ok := registry.DetectProjectFramework(a.selectedDir, fw.Ecosystem); ok {
		fw = detected
	}
	a.selectedFramework = fw
	a.screen = ScreenPackages
	a.packages = screens.NewPackages(a.width, a.height, fw, a.selectedDir).WithConfirmLabel("install")
	return a, a.packages.Init()
}

// installBrowsedPackages installs the cart into the current project with the
// package manager its lockfile points to.
func (a App) installBrowsedPackages() (App, tea.Cmd) {
	cart := a.packages.SelectedPackages()
	if len(cart) == 0 {
		a.browseMode = false
		a.screen = ScreenWelcome
		return a, nil
	}

	pm := packagemanager.DetectFromLockfile(a.selectedDir)
	if pm == packagemanager.None {
		pm = a.defaultPM
	}
	if issues := installPreflight(a.selectedFramework, pm); scaffold.HasBlocking(issues) {
		a.packages = a.packages.WithStatus("Cannot install: " + issues[0].Message)
		return a, nil
	}
	steps := scaffold.InstallPlan(a.selectedDir, a.selectedFramework, cart, pm)
	a.screen = ScreenExec
	a.exec = screens.NewInstallExec(a.width, a.height, toExecSteps(steps))
	return a, a.exec.Init()
}

// installPreflight is a variable so tests do not depend on the machine's tools.
var installPreflight = scaffold.InstallPreflight

func toExecSteps(steps []scaffold.Step) []screens.ExecStep {
	execSteps := make([]screens.ExecStep, len(steps))
	for i, s := range steps {
		execSteps[i] = screens.ExecStep{Label: s.Label, Cmd: s.Cmd, Fn: s.Fn, StreamFn: s.StreamFn}
	}
	return execSteps
}

func browseFallbackFramework(eco ecosystem.Ecosystem) registry.Framework {
	switch eco {
	case ecosystem.ECOSYSTEM_PHP:
		return registry.Framework{ID: "vanilla-php", Name: "PHP project", Ecosystem: "php"}
	case ecosystem.ECOSYSTEM_JS, ecosystem.ECOSYSTEM_BOTH:
		return registry.Framework{ID: "vanilla-vite", Name: "JS project", Ecosystem: "js"}
	default:
		return registry.Framework{ID: "vanilla-vite", Name: "project", Ecosystem: "js"}
	}
}
