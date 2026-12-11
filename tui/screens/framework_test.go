package screens

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/slouowzee/kapi/internal/registry"
	"github.com/slouowzee/kapi/internal/trends"
)

func newLoadedFrameworkModel(frameworks ...registry.Framework) FrameworkModel {
	m := FrameworkModel{
		ecosystem:    "js",
		statsCache:   make(map[string]trends.Stats),
		statsPending: make(map[string]bool),
	}
	m, _ = m.Update(frameworksLoadedMsg{frameworks: frameworks})
	return m
}

func TestFramework_TrendsRequestedOnlyForFocused(t *testing.T) {
	// Eagerly fetching every framework's trends on load is what exhausts the
	// unauthenticated GitHub rate limit and downloads megabytes of packagist
	// data up front; only the one under the cursor should be requested.
	fws := []registry.Framework{
		{ID: "nextjs", Ecosystem: "js"},
		{ID: "nuxt", Ecosystem: "js"},
		{ID: "astro", Ecosystem: "js"},
		{ID: "sveltekit", Ecosystem: "js"},
	}
	m := newLoadedFrameworkModel(fws...)

	if !m.statsPending["nextjs"] {
		t.Error("trends for the focused (first) framework should have been requested")
	}
	for _, id := range []string{"nuxt", "astro", "sveltekit"} {
		if m.statsPending[id] || m.statsCache[id] != (trends.Stats{}) {
			t.Errorf("trends for %q must not be requested until it is focused", id)
		}
	}
}

func TestFramework_CursorMoveRequestsTrendsOnceThenCaches(t *testing.T) {
	fws := []registry.Framework{
		{ID: "nextjs", Ecosystem: "js"},
		{ID: "nuxt", Ecosystem: "js"},
	}
	m := newLoadedFrameworkModel(fws...)
	if !m.statsPending["nextjs"] {
		t.Fatal("initial cursor should request trends")
	}
	m, _ = m.Update(trendsLoadedMsg{frameworkID: "nextjs", stats: trends.Stats{Stars: 5}})

	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if cmd == nil || !m.statsPending["nuxt"] {
		t.Fatal("moving the cursor to an uncached framework should request its trends")
	}
	m, _ = m.Update(trendsLoadedMsg{frameworkID: "nuxt", stats: trends.Stats{Stars: 10}})

	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if cmd != nil {
		t.Error("moving back to an already-cached framework must not refetch trends")
	}
}

func TestFramework_SearchRefocusesAndRequestsTrends(t *testing.T) {
	fws := []registry.Framework{
		{ID: "nextjs", Name: "Next.js", Ecosystem: "js"},
		{ID: "nuxt", Name: "Nuxt", Ecosystem: "js"},
	}
	m := newLoadedFrameworkModel(fws...)
	m, _ = m.Update(trendsLoadedMsg{frameworkID: "nextjs", stats: trends.Stats{Stars: 5}})

	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("nuxt")})

	if len(m.visible) != 1 || m.visible[0].ID != "nuxt" {
		t.Fatalf("visible = %v, want only nuxt", m.visible)
	}
	if cmd == nil || !m.statsPending["nuxt"] {
		t.Error("filtering onto a new focused framework should request its trends")
	}
}

func TestRenderStats_ShowsLoadingUntilCached(t *testing.T) {
	m := newLoadedFrameworkModel(registry.Framework{ID: "nextjs", Name: "Next.js", Ecosystem: "js"})

	if got := m.renderStats(); !contains(got, "Loading stats") {
		t.Errorf("renderStats() = %q, want a loading indicator before trends arrive", got)
	}

	m, _ = m.Update(trendsLoadedMsg{frameworkID: "nextjs", stats: trends.Stats{Stars: 42, LatestVersion: "1.0.0"}})
	if got := m.renderStats(); contains(got, "Loading stats") {
		t.Errorf("renderStats() = %q, should no longer show the loading indicator", got)
	}
}

func TestFramework_Variants(t *testing.T) {
	fws := []registry.Framework{
		{ID: "symfony", Name: "Symfony", Variant: "Web app", Ecosystem: "js"},
		{ID: "symfony-skeleton", Name: "Symfony", Variant: "Minimal skeleton", VariantOf: "symfony", Ecosystem: "js"},
		{ID: "api-platform", Name: "Symfony", Variant: "API Platform", VariantOf: "symfony", Ecosystem: "js"},
		{ID: "slim", Name: "Slim", Ecosystem: "js"},
	}
	right := tea.KeyMsg{Type: tea.KeyRight}
	left := tea.KeyMsg{Type: tea.KeyLeft}
	enter := tea.KeyMsg{Type: tea.KeyEnter}

	t.Run("only parents are listed", func(t *testing.T) {
		m := newLoadedFrameworkModel(fws...)
		if len(m.visible) != 2 || m.visible[0].ID != "symfony" || m.visible[1].ID != "slim" {
			t.Fatalf("visible = %v", m.visible)
		}
	})

	t.Run("arrows cycle and enter picks the variant", func(t *testing.T) {
		m := newLoadedFrameworkModel(fws...)
		m, _ = m.Update(right)
		m, _ = m.Update(right)
		m, _ = m.Update(right) // wraps back to the parent
		m, _ = m.Update(left)  // wraps to the last variant
		m, _ = m.Update(enter)
		if !m.Done() || m.SelectedFramework().ID != "api-platform" {
			t.Errorf("selected %q, want api-platform", m.SelectedFramework().ID)
		}
	})

	t.Run("arrows do nothing without variants", func(t *testing.T) {
		m := newLoadedFrameworkModel(fws...)
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m, _ = m.Update(right)
		m, _ = m.Update(enter)
		if m.SelectedFramework().ID != "slim" {
			t.Errorf("selected %q, want slim", m.SelectedFramework().ID)
		}
	})

	t.Run("search matches a variant and picks it", func(t *testing.T) {
		m := newLoadedFrameworkModel(fws...)
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("api")})
		m, _ = m.Update(enter)
		if m.SelectedFramework().ID != "api-platform" {
			t.Errorf("selected %q, want api-platform", m.SelectedFramework().ID)
		}
	})
}

func TestFramework_Options(t *testing.T) {
	next := registry.Framework{ID: "nextjs", Name: "Next.js", Ecosystem: "js", Options: []registry.Option{
		{ID: "defaults", Label: "Defaults", Args: []string{"--yes"}},
		{ID: "src-dir", Label: "src/", Args: []string{"--src-dir"}},
	}}
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	space := tea.KeyMsg{Type: tea.KeySpace}
	down := tea.KeyMsg{Type: tea.KeyDown}

	m := newLoadedFrameworkModel(next)
	m, _ = m.Update(enter)
	if m.Done() || !m.configuring {
		t.Fatal("a framework with options must open its options step first")
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.configuring || m.IsBack() {
		t.Fatal("esc leaves the options step for the list, not the screen")
	}

	m, _ = m.Update(enter)
	m, _ = m.Update(down)
	m, _ = m.Update(space)
	m, _ = m.Update(enter)
	got := m.SelectedFramework()
	if !m.Done() || strings.Join(got.Chosen, ",") != "src-dir" || strings.Join(got.OptionArgs(), " ") != "--src-dir" {
		t.Errorf("chosen = %v, args = %v", got.Chosen, got.OptionArgs())
	}
	if !strings.Contains(got.Label(), "(src/)") {
		t.Errorf("Label() = %q should list the chosen options", got.Label())
	}
}

func TestFramework_Version(t *testing.T) {
	sf := registry.Framework{ID: "symfony", Name: "Symfony", Ecosystem: "js", EOLProduct: "symfony"}
	releases := []trends.Release{{Cycle: "8.2"}, {Cycle: "8.1"}, {Cycle: "7.4", LTS: true, EOL: "2029-11-30"}}
	enter := tea.KeyMsg{Type: tea.KeyEnter}

	tests := []struct {
		name string
		keys []tea.KeyType
		want string
	}{
		{name: "latest leaves the version empty", want: ""},
		{name: "right picks the next cycle", keys: []tea.KeyType{tea.KeyRight}, want: "8.1"},
		{name: "left wraps to the oldest", keys: []tea.KeyType{tea.KeyLeft}, want: "7.4"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newLoadedFrameworkModel(sf)
			m, cmd := m.Update(enter)
			if !m.configuring || cmd == nil {
				t.Fatal("a framework with releases opens the configure step and loads them")
			}
			m, _ = m.Update(releasesLoadedMsg{product: "symfony", releases: releases})
			if !strings.Contains(m.View(), "latest (8.2)") {
				t.Errorf("view should show the latest cycle:\n%s", m.View())
			}
			for _, k := range tt.keys {
				m, _ = m.Update(tea.KeyMsg{Type: k})
			}
			m, _ = m.Update(enter)
			if got := m.SelectedFramework().Version; !m.Done() || got != tt.want {
				t.Errorf("version = %q, want %q", got, tt.want)
			}
		})
	}

	t.Run("unavailable releases still continue with the latest", func(t *testing.T) {
		m := newLoadedFrameworkModel(sf)
		m, _ = m.Update(enter)
		m, _ = m.Update(releasesLoadedMsg{product: "symfony", err: errors.New("offline")})
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
		m, _ = m.Update(enter)
		if !m.Done() || m.SelectedFramework().Version != "" {
			t.Errorf("version = %q, want latest", m.SelectedFramework().Version)
		}
	})
}
