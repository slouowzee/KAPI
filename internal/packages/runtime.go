package packages

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// PHPRequirement returns the "php" constraint of the newest stable release
// of a Packagist package within cycle ("7.4", "12"), or of its newest stable
// release when cycle is empty or matches none. "" means no requirement.
func PHPRequirement(ctx context.Context, name, cycle string) (string, error) {
	client := &http.Client{Timeout: detailTimeout}
	// NOTE: p2 metadata is minified: each entry only lists the fields that
	// changed since the previous (newer) one, "__unset" removing a field.
	var payload struct {
		Packages map[string][]map[string]json.RawMessage `json:"packages"`
	}
	if err := getJSON(ctx, client, packagistRepoURL+"/"+name+".json", "application/json", &payload); err != nil {
		return "", fmt.Errorf("fetch %s metadata: %w", name, err)
	}
	var require map[string]string
	newest, found := "", false
	for _, entry := range payload.Packages[name] {
		if raw, ok := entry["require"]; ok {
			require = nil
			_ = json.Unmarshal(raw, &require) // "__unset" leaves it nil
		}
		var version string
		_ = json.Unmarshal(entry["version"], &version)
		version = strings.TrimPrefix(version, "v")
		if version == "" || strings.Contains(version, "-") || strings.HasPrefix(version, "dev") {
			continue
		}
		if cycle != "" && (version == cycle || strings.HasPrefix(version, cycle+".")) {
			return require["php"], nil
		}
		if !found {
			newest, found = require["php"], true
		}
	}
	return newest, nil
}

// NodeRequirement returns the engines.node constraint of an npm package at
// version (an exact version or a dist-tag such as "latest"); "" means none.
func NodeRequirement(ctx context.Context, name, version string) (string, error) {
	client := &http.Client{Timeout: detailTimeout}
	var manifest struct {
		Engines map[string]string `json:"engines"`
	}
	endpoint := npmRegistryURL + "/" + url.PathEscape(name) + "/" + url.PathEscape(version)
	if err := getJSON(ctx, client, endpoint, "application/json", &manifest); err != nil {
		return "", fmt.Errorf("fetch %s@%s: %w", name, version, err)
	}
	return manifest.Engines["node"], nil
}
