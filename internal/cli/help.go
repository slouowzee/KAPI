package cli

import (
	"fmt"

	"github.com/slouowzee/kapi/internal/updater"
	"github.com/slouowzee/kapi/tui/styles"
)

func PrintHelp() {
	PrintLogoAndTitle("Keep Accelerating Project Initialization")
	fmt.Println("  " + styles.DimStyle.Render("Version: "+updater.CurrentVersion))
	fmt.Println()
	fmt.Println(styles.MutedStyle.Render("  Usage:"))
	fmt.Println("    " + styles.SelectedStyle.Render("kapi") + "                   Launch the interactive TUI")
	fmt.Println("    " + styles.SelectedStyle.Render("kapi new <dir>") + "         Scaffold without the wizard (see kapi new --help)")
	fmt.Println("    " + styles.SelectedStyle.Render("kapi preset") + "            List or remove saved presets")
	fmt.Println("    " + styles.SelectedStyle.Render("kapi config <k>") + "        Read a configuration value")
	fmt.Println("    " + styles.SelectedStyle.Render("kapi config <k> <v>") + "    Set a configuration value")
	fmt.Println("    " + styles.SelectedStyle.Render("kapi freeze [key]") + "      Freeze a package version")
	fmt.Println("    " + styles.SelectedStyle.Render("kapi unfreeze [key]") + "    Unfreeze a package version")
	fmt.Println("    " + styles.SelectedStyle.Render("kapi shell-init [sh]") + "   Print the shell integration (auto cd)")
	fmt.Println("    " + styles.SelectedStyle.Render("kapi doctor") + "            Check the tools and setup kapi relies on")
	fmt.Println("    " + styles.SelectedStyle.Render("kapi version") + "           Show the current version")
	fmt.Println("    " + styles.SelectedStyle.Render("kapi help") + "              Show this help message")
	fmt.Println()
}
