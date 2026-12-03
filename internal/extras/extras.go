// Package extras describes the optional project files kapi can generate on
// top of what the framework creates.
package extras

import (
	"fmt"
	"slices"
	"strings"
)

// License keys are the ones of the GitHub licenses API.
const (
	LICENSE_MIT    = "mit"
	LICENSE_APACHE = "apache-2.0"
	LICENSE_GPL    = "gpl-3.0"
)

const (
	UPDATES_DEPENDABOT = "dependabot"
	UPDATES_RENOVATE   = "renovate"
)

// Licenses and Updates list the choices in display order; "" is none.
var (
	Licenses = []string{"", LICENSE_MIT, LICENSE_APACHE, LICENSE_GPL}
	Updates  = []string{"", UPDATES_DEPENDABOT, UPDATES_RENOVATE}
)

type Extras struct {
	License string `json:"license,omitempty"`
	// Updates is the dependency update bot; Dependabot and Renovate would
	// open duplicate pull requests, so only one can be picked.
	Updates       string `json:"updates,omitempty"`
	Readme        bool   `json:"readme,omitempty"`
	Gitattributes bool   `json:"gitattributes,omitempty"`
	Nvmrc         bool   `json:"nvmrc,omitempty"`
	Security      bool   `json:"security,omitempty"`
	CodeOfConduct bool   `json:"code_of_conduct,omitempty"`
	Codeowners    bool   `json:"codeowners,omitempty"`
	ReleasePlease bool   `json:"release_please,omitempty"`
	Docker        bool   `json:"docker,omitempty"`
	Devcontainer  bool   `json:"devcontainer,omitempty"`
}

// File is one toggleable extra: its `kapi new --extras` name, its label and
// the field it sets.
type File struct {
	Name  string
	Label string
	Field func(*Extras) *bool
	// JSOnly files are pointless in a PHP project.
	JSOnly bool
	// Container files only apply to frameworks that run as a server.
	Container bool
}

var Files = []File{
	{Name: "readme", Label: "README.md (if missing)", Field: func(e *Extras) *bool { return &e.Readme }},
	{Name: "gitattributes", Label: ".gitattributes (if missing)", Field: func(e *Extras) *bool { return &e.Gitattributes }},
	{Name: "nvmrc", Label: ".nvmrc (current Node version)", Field: func(e *Extras) *bool { return &e.Nvmrc }, JSOnly: true},
	{Name: "security", Label: "SECURITY.md", Field: func(e *Extras) *bool { return &e.Security }},
	{Name: "coc", Label: "CODE_OF_CONDUCT.md", Field: func(e *Extras) *bool { return &e.CodeOfConduct }},
	{Name: "codeowners", Label: "CODEOWNERS", Field: func(e *Extras) *bool { return &e.Codeowners }},
	{Name: "release", Label: "release-please workflow (GitHub)", Field: func(e *Extras) *bool { return &e.ReleasePlease }},
	{Name: "docker", Label: "Dockerfile, compose.yaml, .dockerignore", Field: func(e *Extras) *bool { return &e.Docker }, Container: true},
	{Name: "devcontainer", Label: ".devcontainer (VS Code, Codespaces)", Field: func(e *Extras) *bool { return &e.Devcontainer }},
}

// LicenseLabel names a license key for display.
func LicenseLabel(key string) string {
	switch key {
	case LICENSE_MIT:
		return "MIT"
	case LICENSE_APACHE:
		return "Apache-2.0"
	case LICENSE_GPL:
		return "GPL-3.0"
	}
	return "None"
}

// UpdatesLabel names an update bot for display.
func UpdatesLabel(key string) string {
	switch key {
	case UPDATES_DEPENDABOT:
		return "Dependabot"
	case UPDATES_RENOVATE:
		return "Renovate"
	}
	return "None"
}

// Summary describes the extras in one line, "none" when there are none.
func (e Extras) Summary() string {
	var parts []string
	if e.License != "" {
		parts = append(parts, LicenseLabel(e.License))
	}
	if e.Updates != "" {
		parts = append(parts, UpdatesLabel(e.Updates))
	}
	for _, f := range Files {
		if *f.Field(&e) {
			parts = append(parts, f.Name)
		}
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, "  ·  ")
}

// SetFiles replaces the toggled files with a comma-separated list of names;
// "none" or "" turns them all off.
func (e *Extras) SetFiles(list string) error {
	for _, f := range Files {
		*f.Field(e) = false
	}
	for _, name := range strings.Split(list, ",") {
		name = strings.TrimSpace(name)
		if name == "" || name == "none" {
			continue
		}
		found := false
		for _, f := range Files {
			if f.Name == name {
				*f.Field(e) = true
				found = true
			}
		}
		if !found {
			return fmt.Errorf("unknown extra %q: use %s", name, FileNames())
		}
	}
	return nil
}

// FileNames lists the names SetFiles accepts.
func FileNames() string {
	names := make([]string, len(Files))
	for i, f := range Files {
		names[i] = f.Name
	}
	return strings.Join(names, ", ")
}

// ValidLicense and ValidUpdates check a `kapi new` value.
func ValidLicense(key string) bool { return slices.Contains(Licenses, key) }
func ValidUpdates(key string) bool { return slices.Contains(Updates, key) }
