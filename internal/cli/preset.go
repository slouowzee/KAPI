package cli

import (
	"fmt"
	"os"
	"sort"

	"github.com/slouowzee/kapi/internal/config"
	"github.com/slouowzee/kapi/internal/preset"
	"github.com/slouowzee/kapi/tui/styles"
)

func HandlePreset(args []string) {
	switch {
	case len(args) == 0 || (len(args) == 1 && args[0] == "list"):
		listPresets()
	case len(args) == 2 && args[0] == "rm":
		found, err := preset.Remove(args[1])
		if err != nil {
			fail("could not remove the preset: %v", err)
		}
		if !found {
			fail("unknown preset %q", args[1])
		}
		fmt.Println(styles.SuccessStyle.Render("✓ Removed preset " + args[1]))
	default:
		fmt.Println(styles.MutedStyle.Render("  Usage:"))
		fmt.Println("    " + styles.SelectedStyle.Render("kapi preset") + "             List the saved presets")
		fmt.Println("    " + styles.SelectedStyle.Render("kapi preset rm <name>") + "   Remove a preset")
		fmt.Println()
		fmt.Println("  " + styles.DimStyle.Render("Save one from the summary screen of the wizard, use one with kapi new <dir> --preset <name>."))
		if len(args) > 0 && args[0] != "--help" && args[0] != "-h" {
			os.Exit(1)
		}
	}
}

func listPresets() {
	cfg, err := config.Load()
	if err != nil {
		fail("could not load config: %v", err)
	}
	if len(cfg.Presets) == 0 {
		fmt.Println(styles.DimStyle.Render("  No preset saved: use \"Save as preset\" on the summary screen of the wizard."))
		return
	}
	names := make([]string, 0, len(cfg.Presets))
	for name := range cfg.Presets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		summary, err := preset.Summary(cfg.Presets[name])
		if err != nil {
			summary = styles.ErrorStyle.Render(err.Error())
		}
		fmt.Printf("  %s%s\n", styles.SelectedStyle.Render(fmt.Sprintf("%-20s", name)), styles.DimStyle.Render(summary))
	}
}
