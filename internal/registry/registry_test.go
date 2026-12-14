package registry

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoad_ReturnsFrameworks(t *testing.T) {
	frameworks, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if len(frameworks) == 0 {
		t.Fatal("Load() returned empty slice, expected at least one framework")
	}
}

func TestLoad_AllFrameworksHaveRequiredFields(t *testing.T) {
	frameworks, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	for _, f := range frameworks {
		if f.ID == "" {
			t.Errorf("framework %q has empty ID", f.Name)
		}
		if f.Name == "" {
			t.Errorf("framework ID=%q has empty Name", f.ID)
		}
		if f.Ecosystem == "" {
			t.Errorf("framework %q (ID=%q) has empty Ecosystem", f.Name, f.ID)
		}
	}
}

func TestLoad_EcosystemValues(t *testing.T) {
	frameworks, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	validEcosystems := map[string]bool{"php": true, "js": true, "ts": true}
	for _, f := range frameworks {
		if !validEcosystems[f.Ecosystem] {
			t.Errorf("framework %q has unexpected ecosystem %q", f.Name, f.Ecosystem)
		}
	}
}

func TestLoad_UniqueIDs(t *testing.T) {
	frameworks, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	seen := make(map[string]bool, len(frameworks))
	for _, f := range frameworks {
		if seen[f.ID] {
			t.Errorf("duplicate framework ID: %q", f.ID)
		}
		seen[f.ID] = true
	}
}

func TestLoad_IsIdempotent(t *testing.T) {
	first, err := Load()
	if err != nil {
		t.Fatalf("first Load() error: %v", err)
	}
	second, err := Load()
	if err != nil {
		t.Fatalf("second Load() error: %v", err)
	}
	if len(first) != len(second) {
		t.Errorf("Load() returned different lengths: %d vs %d", len(first), len(second))
	}
}

func TestLoad_FrameworksCanBeDetected(t *testing.T) {
	frameworks, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range frameworks {
		// NOTE: a variant without its own rule is detected as its framework.
		if f.ID != "vanilla-php" && f.VariantOf == "" && len(f.Detect) == 0 {
			t.Errorf("framework %q has no detect rule", f.ID)
		}
	}
}

func TestLoad_Variants(t *testing.T) {
	frameworks, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]Framework{}
	for _, f := range frameworks {
		ids[f.ID] = f
	}
	for _, f := range frameworks {
		if f.VariantOf == "" {
			continue
		}
		parent, ok := ids[f.VariantOf]
		switch {
		case !ok:
			t.Errorf("variant %q: unknown parent %q", f.ID, f.VariantOf)
		case parent.VariantOf != "":
			t.Errorf("variant %q: parent %q is itself a variant", f.ID, parent.ID)
		case parent.Variant == "" || f.Variant == "":
			t.Errorf("variant %q and its parent need a variant label", f.ID)
		}
	}

	js := ids["react-vite-js"]
	if js.Name != "React" || js.Ecosystem != "js" || js.NpmPackage != "react" || js.Label() != "React · JavaScript" {
		t.Errorf("react-vite-js does not inherit from react-vite: %+v", js)
	}
	if ids["api-platform"].PackagistPackage != "api-platform/core" {
		t.Error("a variant's own fields must win over the parent's")
	}

	got := []string{}
	for _, f := range Variants(frameworks, "symfony") {
		got = append(got, f.ID)
	}
	if strings.Join(got, ",") != "symfony,symfony-skeleton,api-platform" {
		t.Errorf("Variants(symfony) = %v", got)
	}
	if Variants(frameworks, "slim") != nil {
		t.Error("a framework without variants has none")
	}
}

func TestDetectProjectFramework(t *testing.T) {
	tests := []struct {
		name      string
		eco       string
		file      string
		manifest  string
		wantID    string
		wantFound bool
	}{
		{name: "next app", eco: "js", file: "package.json", manifest: `{"dependencies":{"next":"15","react":"19"}}`, wantID: "nextjs", wantFound: true},
		{name: "remix beats react vite", eco: "js", file: "package.json", manifest: `{"dependencies":{"@remix-run/react":"2","react":"19"},"devDependencies":{"vite":"6"}}`, wantID: "remix", wantFound: true},
		{name: "react with vite", eco: "js", file: "package.json", manifest: `{"dependencies":{"react":"19"},"devDependencies":{"vite":"6"}}`, wantID: "react-vite", wantFound: true},
		{name: "plain vite", eco: "js", file: "package.json", manifest: `{"devDependencies":{"vite":"6"}}`, wantID: "vanilla-vite", wantFound: true},
		{name: "expo beats react native", eco: "js", file: "package.json", manifest: `{"dependencies":{"expo":"52","react-native":"0.76"}}`, wantID: "expo", wantFound: true},
		{name: "laravel", eco: "php", file: "composer.json", manifest: `{"require":{"php":"^8.2","laravel/framework":"^12.0"}}`, wantID: "laravel", wantFound: true},
		{name: "api platform beats symfony", eco: "php", file: "composer.json", manifest: `{"require":{"symfony/framework-bundle":"7","api-platform/core":"4"}}`, wantID: "api-platform", wantFound: true},
		{name: "drupal alternative dependency", eco: "php", file: "composer.json", manifest: `{"require":{"drupal/core":"^11"}}`, wantID: "drupal", wantFound: true},
		{name: "wrong ecosystem", eco: "php", file: "package.json", manifest: `{"dependencies":{"next":"15"}}`, wantFound: false},
		{name: "unknown dependencies", eco: "js", file: "package.json", manifest: `{"dependencies":{"lodash":"4"}}`, wantFound: false},
		{name: "invalid manifest", eco: "js", file: "package.json", manifest: `{not json`, wantFound: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, tt.file), []byte(tt.manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			fw, found := DetectProjectFramework(dir, tt.eco)
			if found != tt.wantFound || fw.ID != tt.wantID {
				t.Errorf("DetectProjectFramework = (%q, %v), want (%q, %v)", fw.ID, found, tt.wantID, tt.wantFound)
			}
		})
	}
}

func TestProjectDependencies(t *testing.T) {
	tests := []struct {
		name  string
		eco   string
		files map[string]string
		want  []Dependency
	}{
		{
			name: "npm with installed versions",
			eco:  "js",
			files: map[string]string{
				"package.json":                        `{"dependencies":{"react":"^19.0.0","@scope/ui":"1"},"devDependencies":{"vite":"^6.0.0"}}`,
				"node_modules/react/package.json":     `{"version":"19.1.0"}`,
				"node_modules/@scope/ui/package.json": `{"version":"1.2.3"}`,
			},
			want: []Dependency{
				{Name: "@scope/ui", Constraint: "1", Version: "1.2.3"},
				{Name: "react", Constraint: "^19.0.0", Version: "19.1.0"},
				{Name: "vite", Constraint: "^6.0.0", Dev: true},
			},
		},
		{
			name: "composer skips platform requirements",
			eco:  "php",
			files: map[string]string{
				"composer.json": `{"require":{"php":"^8.2","ext-json":"*","lib-icu":"*","composer-plugin-api":"^2","laravel/framework":"^12.0"},"require-dev":{"pestphp/pest":"^3.0"}}`,
				"composer.lock": `{"packages":[{"name":"laravel/framework","version":"v12.1.0"}],"packages-dev":[{"name":"pestphp/pest","version":"v3.2.0"}]}`,
			},
			want: []Dependency{
				{Name: "laravel/framework", Constraint: "^12.0", Version: "v12.1.0"},
				{Name: "pestphp/pest", Constraint: "^3.0", Version: "v3.2.0", Dev: true},
			},
		},
		{name: "no manifest", eco: "js", files: map[string]string{}, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tt.files {
				path := filepath.Join(dir, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := ProjectDependencies(dir, tt.eco); !slices.Equal(got, tt.want) {
				t.Errorf("ProjectDependencies = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFramework_Identifies(t *testing.T) {
	fw := Framework{Detect: []string{"react", "vite|rolldown-vite"}}
	for name, want := range map[string]bool{"react": true, "vite": true, "rolldown-vite": true, "zod": false} {
		if got := fw.Identifies(name); got != want {
			t.Errorf("Identifies(%q) = %v, want %v", name, got, want)
		}
	}
}
