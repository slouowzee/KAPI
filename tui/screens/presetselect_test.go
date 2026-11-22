package screens

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/ecosystem"
	"github.com/slouowzee/kapi/internal/preset"
)

func TestPresetSelect(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for name, fw := range map[string]string{"api": "express", "gone": "removed-framework"} {
		if err := preset.Save(name, config.Preset{Framework: fw}); err != nil {
			t.Fatal(err)
		}
	}

	m := NewPresetSelect(80, 24)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.Done() {
		t.Error("a preset with an unknown framework must not be selectable")
	}

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.Done() || m.Selected() != "api" {
		t.Errorf("done=%v selected=%q, want api", m.Done(), m.Selected())
	}
}

func TestBuildMenuItems_Presets(t *testing.T) {
	items := buildMenuItems(ecosystem.ECOSYSTEM_NONE, false, false, "", true)
	if len(items) < 2 || items[1].action != MENU_PRESET {
		t.Errorf("items = %+v, want the preset entry right after new project", items)
	}
	for _, it := range buildMenuItems(ecosystem.ECOSYSTEM_NONE, false, false, "", false) {
		if it.action == MENU_PRESET {
			t.Error("preset entry shown without presets")
		}
	}
}
