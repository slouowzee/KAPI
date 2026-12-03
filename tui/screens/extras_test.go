package screens

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/registry"
)

func extrasKey(k string) tea.KeyMsg {
	switch k {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

func pressExtras(m ExtrasModel, keys ...string) ExtrasModel {
	for _, k := range keys {
		m, _ = m.Update(extrasKey(k))
	}
	return m
}

func TestExtras_Choices(t *testing.T) {
	m := NewExtras(80, 24, registry.Framework{ID: "nextjs", Ecosystem: "js"}, extras.Extras{})
	m = pressExtras(m, "right", "right", "right", "right") // past the last license
	if got := m.Extras().License; got != extras.LICENSE_GPL {
		t.Errorf("license = %q, want the last choice kept", got)
	}
	m = pressExtras(m, "left", "down", "right", "right")
	if ex := m.Extras(); ex.License != extras.LICENSE_APACHE || ex.Updates != extras.UPDATES_RENOVATE {
		t.Errorf("extras = %+v", ex)
	}
}

func TestExtras_ToggleFiles(t *testing.T) {
	m := NewExtras(80, 24, registry.Framework{ID: "nextjs", Ecosystem: "js"}, extras.Extras{Readme: true})
	m = pressExtras(m, "down", "down", " ", "down", " ")
	if ex := m.Extras(); ex.Readme || !ex.Gitattributes {
		t.Errorf("extras = %+v, want README off and .gitattributes on", ex)
	}
	m = pressExtras(m, "enter")
	if !m.Done() {
		t.Error("enter must confirm")
	}
}

func TestExtras_PHPHidesNvmrc(t *testing.T) {
	m := NewExtras(80, 24, registry.Framework{ID: "laravel", Ecosystem: "php"}, extras.Extras{Nvmrc: true})
	if m.Extras().Nvmrc || strings.Contains(m.View(), ".nvmrc") {
		t.Error(".nvmrc must be hidden and off for PHP")
	}
	m = pressExtras(m, "down", "down", "down", "down", "down", "down", "down", "down", "down", "down")
	if m.cursor != m.lastRow() {
		t.Errorf("cursor = %d, want it stopped on the last row %d", m.cursor, m.lastRow())
	}
}

func TestExtras_DockerHiddenForDesktopApps(t *testing.T) {
	m := NewExtras(80, 24, registry.Framework{ID: "electron", Ecosystem: "js"}, extras.Extras{Docker: true, Devcontainer: true})
	if m.Extras().Docker || strings.Contains(m.View(), "Dockerfile") {
		t.Error("Docker must be hidden and off for Electron")
	}
	if !m.Extras().Devcontainer {
		t.Error("the devcontainer stays available")
	}
}
