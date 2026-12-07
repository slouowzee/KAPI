package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slouowzee/kapi/internal/extras"
	"github.com/slouowzee/kapi/internal/gitconfig"
	"github.com/slouowzee/kapi/internal/packagemanager"
)

func TestJsStagingDir(t *testing.T) {
	tests := []struct {
		name string
		eco  string
		dir  string
		want string
	}{
		{name: "valid js name", eco: "js", dir: "/home/me/my-app", want: ""},
		{name: "js uppercase", eco: "js", dir: "/home/me/TP3", want: "/home/me/tp3"},
		{name: "js space", eco: "js", dir: "/home/me/My App", want: "/home/me/my-app"},
		{name: "js leading dot", eco: "js", dir: "/home/me/.app", want: "/home/me/app"},
		{name: "js leading underscore", eco: "js", dir: "/home/me/_app", want: "/home/me/app"},
		{name: "php uppercase is fine", eco: "php", dir: "/home/me/MyApp", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fw := jsfw("nextjs")
			fw.Ecosystem = tt.eco
			want := tt.want
			if want != "" {
				want = filepath.FromSlash(want)
			}
			if got := jsStagingDir(fw, filepath.FromSlash(tt.dir)); got != want {
				t.Errorf("jsStagingDir(%q) = %q, want %q", tt.dir, got, want)
			}
		})
	}
}

func TestPlan_StagesInvalidJsName(t *testing.T) {
	steps := frameworkSteps(filepath.FromSlash("/tmp/x/TP3"), jsfw("nextjs"), packagemanager.NPM)
	labels := stepLabels(steps)
	if len(steps) != 2 || !strings.Contains(labels[0], "create-next-app@latest tp3 ") || labels[1] != "mv tp3 TP3" {
		t.Errorf("steps = %v, want create-next-app in tp3 then mv tp3 TP3", labels)
	}
}

func TestMoveStep(t *testing.T) {
	for _, preExisting := range []bool{false, true} {
		parent := t.TempDir()
		staging, target := filepath.Join(parent, "my-app"), filepath.Join(parent, "My App")
		if err := os.MkdirAll(staging, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(staging, "package.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		if preExisting {
			if err := os.Mkdir(target, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := moveStep(staging, target).Fn(); err != nil {
			t.Fatalf("preExisting=%v: %v", preExisting, err)
		}
		if _, err := os.Stat(filepath.Join(target, "package.json")); err != nil {
			t.Errorf("preExisting=%v: project not moved: %v", preExisting, err)
		}
		if _, err := os.Stat(staging); !os.IsNotExist(err) {
			t.Errorf("preExisting=%v: staging folder still there", preExisting)
		}
	}
}

func TestComposerPackageName(t *testing.T) {
	tests := map[string]string{
		"my-app":      "my-app",
		"MyApp":       "myapp",
		"My Cool App": "my-cool-app",
		"__app__":     "app",
		"app.v2":      "app-v2",
		"!!!":         "app",
	}
	for in, want := range tests {
		if got := composerPackageName(in); got != want {
			t.Errorf("composerPackageName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVanillaPhp_UsesValidComposerName(t *testing.T) {
	steps := Plan("/tmp/x/My App", fw("vanilla-php"), nil, gitconfig.GitConfig{}, packagemanager.None, extras.Extras{})
	found := false
	for _, s := range steps {
		if strings.Contains(s.Label, "composer init") {
			found = true
		}
	}
	if !found {
		t.Fatalf("composer init step missing: %v", stepLabels(steps))
	}
	if got := vanillaPhpComposerName("My App"); got != "my-app/my-app" {
		t.Errorf("composer name = %q, want my-app/my-app", got)
	}
}
