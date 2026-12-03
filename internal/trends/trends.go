package trends

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/slouowzee/kapi/internal/semver"
	"golang.org/x/sync/singleflight"
)

const fetchTimeout = 5 * time.Second

var httpClient = &http.Client{Timeout: fetchTimeout}

var starsGroup singleflight.Group

type Stats struct {
	WeeklyDownloads int64
	Stars           int64
	LatestVersion   string
	Err             error
}

func Fetch(ctx context.Context, npmPackage, packagistPackage, githubRepo string, githubToken string) Stats {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	var stats Stats

	switch {
	case npmPackage != "":
		stats.WeeklyDownloads, stats.LatestVersion, stats.Err = cachedRegistryStats(ctx, "npm:"+npmPackage, func(ctx context.Context) (int64, string, error) {
			return fetchNpm(ctx, npmPackage)
		})
	case packagistPackage != "":
		stats.WeeklyDownloads, stats.LatestVersion, stats.Err = cachedRegistryStats(ctx, "packagist:"+packagistPackage, func(ctx context.Context) (int64, string, error) {
			return fetchPackagist(ctx, packagistPackage)
		})
	}

	if githubRepo != "" {
		stars, err := fetchGithubStars(ctx, githubRepo, githubToken)
		if err != nil {
			if stats.Err == nil {
				stats.Err = err
			}
		} else {
			stats.Stars = stars
		}
	}

	return stats
}

// cachedRegistryStats returns the downloads and latest version from the
// cache, fetching and caching them on a miss. Errors are not cached.
func cachedRegistryStats(ctx context.Context, key string, fetch func(context.Context) (int64, string, error)) (int64, string, error) {
	if e, ok := cacheGet(key); ok {
		return e.Downloads, e.Version, nil
	}
	dl, ver, err := fetch(ctx)
	if err != nil {
		return 0, "", err
	}
	cachePut(key, cacheEntry{Downloads: dl, Version: ver})
	return dl, ver, nil
}

func fetchNpm(ctx context.Context, pkg string) (int64, string, error) {
	encoded := url.PathEscape(pkg)

	dlURL := fmt.Sprintf("https://api.npmjs.org/downloads/point/last-week/%s", encoded)
	var dlResp struct {
		Downloads int64 `json:"downloads"`
	}
	if err := getJSON(ctx, dlURL, &dlResp); err != nil {
		return 0, "", err
	}

	metaURL := fmt.Sprintf("https://registry.npmjs.org/%s/latest", encoded)
	var metaResp struct {
		Version string `json:"version"`
	}
	if err := getJSON(ctx, metaURL, &metaResp); err != nil {
		return dlResp.Downloads, "", err
	}

	return dlResp.Downloads, metaResp.Version, nil
}

// fetchPackagist uses the stats endpoint rather than the full package
// document (packages/{pkg}.json), which carries the readme, every version's
// full metadata and can run into megabytes for popular packages (symfony/symfony
// alone is ~5MB) — stats.json has the same downloads total and version list
// in a few kilobytes.
func fetchPackagist(ctx context.Context, pkg string) (int64, string, error) {
	url := fmt.Sprintf("https://packagist.org/packages/%s/stats.json", pkg)

	var resp struct {
		Downloads struct {
			Total int64 `json:"total"`
		} `json:"downloads"`
		Versions []string `json:"versions"`
	}
	if err := getJSON(ctx, url, &resp); err != nil {
		return 0, "", err
	}

	latest := ""
	for _, v := range resp.Versions {
		if !strings.Contains(v, "dev") && !strings.HasPrefix(v, "v0.") {
			if latest == "" || semver.Greater(v, latest) {
				latest = v
			}
		}
	}

	return resp.Downloads.Total, latest, nil
}

func fetchGithubStars(ctx context.Context, repo string, token string) (int64, error) {
	return FetchStars(ctx, repo, token)
}

func FetchStars(ctx context.Context, repo string, token string) (int64, error) {
	if e, ok := cacheGet("stars:" + repo); ok {
		return e.Stars, nil
	}

	v, err, _ := starsGroup.Do(repo, func() (interface{}, error) {
		url := fmt.Sprintf("https://api.github.com/repos/%s", repo)

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return int64(0), err
		}
		req.Header.Set("User-Agent", "kapi-cli")
		req.Header.Set("Accept", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}

		resp, err := httpClient.Do(req)
		if err != nil {
			return int64(0), err
		}
		defer func() { _ = resp.Body.Close() }()

		if resp.StatusCode != http.StatusOK {
			return int64(0), fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
		}

		var payload struct {
			Stars int64 `json:"stargazers_count"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			return int64(0), err
		}

		cachePut("stars:"+repo, cacheEntry{Stars: payload.Stars})

		return payload.Stars, nil
	})

	if err != nil {
		return 0, err
	}
	return v.(int64), nil
}

func getJSON(ctx context.Context, url string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "kapi-cli")
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	return json.NewDecoder(resp.Body).Decode(dest)
}
