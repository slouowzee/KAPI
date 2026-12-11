package scaffold

import (
	"context"
	"os/exec"
	"strings"

	"github.com/slouowzee/kapi/internal/packagemanager"
	"github.com/slouowzee/kapi/internal/packages"
	"github.com/slouowzee/kapi/internal/registry"
	"github.com/slouowzee/kapi/internal/trends"
)

// runtimeRequirement returns the runtime the framework (at its picked
// version) runs on, "php" or "node", and the constraint its package
// declares; tool is "" when there is nothing to check.
func runtimeRequirement(ctx context.Context, fw registry.Framework, pm packagemanager.PM) (tool, constraint string, err error) {
	switch {
	case fw.Ecosystem == "php" && fw.PackagistPackage != "":
		c, err := packages.PHPRequirement(ctx, fw.PackagistPackage, fw.Version)
		return "php", c, err
	case fw.Ecosystem == "js" && fw.NpmPackage != "" && pm != packagemanager.Bun && fw.PackageManager != "bun":
		version := "latest"
		if fw.Version != "" && fw.EOLProduct != "" {
			releases, err := trends.Releases(ctx, fw.EOLProduct)
			if err != nil {
				return "", "", err
			}
			for _, r := range releases {
				if r.Cycle == fw.Version && r.Latest != "" {
					version = r.Latest
				}
			}
		}
		c, err := packages.NodeRequirement(ctx, fw.NpmPackage, version)
		return "node", c, err
	}
	return "", "", nil
}

// localVersion returns the installed version of php or node, "" if unknown.
func localVersion(tool string) string {
	args := []string{"--version"}
	if tool == "php" {
		args = []string{"-r", "echo PHP_VERSION;"}
	}
	out, err := exec.Command(tool, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
