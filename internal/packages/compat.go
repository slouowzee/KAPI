package packages

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/slouowzee/kapi/internal/semver"
)

// Compat says whether the newest release of a package accepts the versions
// of the framework's core packages.
type Compat struct {
	OK bool
	// Core and Constraint are the requirement the newest release fails.
	Core       string
	Constraint string
	// Suggest is the newest release that accepts the core versions, "" when
	// none does.
	Suggest string
}

type release struct {
	version string
	reqs    map[string]string
}

// CheckCompat checks a package against core, the framework's core packages
// and the version the project will get (laravel/framework → 12.77.0); a key
// ending in "/" covers a whole vendor ("illuminate/"). PHP
// packages are checked on their require, npm ones on their peerDependencies;
// a requirement that cannot be parsed counts as satisfied.
func CheckCompat(ctx context.Context, name string, isPhp bool, core map[string]string) (Compat, error) {
	var releases []release
	var err error
	if isPhp {
		releases, err = packagistReleases(ctx, name)
	} else {
		releases, err = npmReleases(ctx, name)
	}
	if err != nil {
		return Compat{}, err
	}
	if len(releases) == 0 {
		return Compat{OK: true}, nil
	}

	failing := func(r release) (string, string) {
		names := make([]string, 0, len(r.reqs))
		for name := range r.reqs {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			version, ok := coreVersion(core, name)
			if !ok {
				continue
			}
			if match, known := semver.Satisfies(version, r.reqs[name], isPhp); known && !match {
				return name, r.reqs[name]
			}
		}
		return "", ""
	}
	pkg, c := failing(releases[0])
	if pkg == "" {
		return Compat{OK: true}, nil
	}
	out := Compat{Core: pkg, Constraint: c}
	for _, r := range releases[1:] {
		if p, _ := failing(r); p == "" {
			out.Suggest = r.version
			break
		}
	}
	return out, nil
}

func coreVersion(core map[string]string, name string) (string, bool) {
	if v, ok := core[name]; ok {
		return v, true
	}
	vendor, _, _ := strings.Cut(name, "/")
	v, ok := core[vendor+"/"]
	return v, ok
}

func stable(version string) bool {
	return version != "" && !strings.Contains(version, "-") && !strings.HasPrefix(version, "dev")
}

// packagistReleases returns the stable releases, newest first, with their
// require; p2 metadata is minified, each entry only carrying changed fields.
func packagistReleases(ctx context.Context, name string) ([]release, error) {
	client := &http.Client{Timeout: versionsTimeout}
	var payload struct {
		Packages map[string][]map[string]json.RawMessage `json:"packages"`
	}
	if err := getJSON(ctx, client, packagistRepoURL+"/"+name+".json", "application/json", &payload); err != nil {
		return nil, fmt.Errorf("fetch %s metadata: %w", name, err)
	}
	var out []release
	var require map[string]string
	for _, entry := range payload.Packages[name] {
		if raw, ok := entry["require"]; ok {
			require = nil
			_ = json.Unmarshal(raw, &require) // "__unset" leaves it nil
		}
		var version string
		_ = json.Unmarshal(entry["version"], &version)
		if stable(strings.TrimPrefix(version, "v")) {
			out = append(out, release{version: version, reqs: require})
		}
	}
	return out, nil
}

// npmReleases returns the stable releases with their peerDependencies, the
// latest dist-tag first, then newest first.
func npmReleases(ctx context.Context, name string) ([]release, error) {
	client := &http.Client{Timeout: versionsTimeout}
	var payload struct {
		DistTags map[string]string `json:"dist-tags"`
		Versions map[string]struct {
			Peer map[string]string `json:"peerDependencies"`
		} `json:"versions"`
	}
	if err := getJSON(ctx, client, npmRegistryURL+"/"+url.PathEscape(name), npmAbbreviatedMetadata, &payload); err != nil {
		return nil, fmt.Errorf("fetch %s metadata: %w", name, err)
	}
	latest := payload.DistTags["latest"]
	var out []release
	for v, meta := range payload.Versions {
		if stable(v) && (latest == "" || semver.Compare(v, latest) <= 0) {
			out = append(out, release{version: v, reqs: meta.Peer})
		}
	}
	sort.Slice(out, func(i, j int) bool { return semver.Greater(out[i].version, out[j].version) })
	return out, nil
}
