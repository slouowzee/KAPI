package trends

import (
	"context"
	"fmt"
	"net/url"
	"sync"
)

// Release is a maintained release cycle of a framework, from endoflife.date.
type Release struct {
	Cycle  string // "7.4", "12"
	LTS    bool
	Latest string // "7.4.26"
	EOL    string // end of support, YYYY-MM-DD; "" when unknown
}

var (
	releasesMu    sync.Mutex
	releasesCache = map[string][]Release{}
)

// Releases returns the maintained cycles of an endoflife.date product, newest
// first. Successful answers are cached for the process: cycles change a few
// times a year.
func Releases(ctx context.Context, product string) ([]Release, error) {
	releasesMu.Lock()
	cached, ok := releasesCache[product]
	releasesMu.Unlock()
	if ok {
		return cached, nil
	}

	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	var payload struct {
		Result struct {
			Releases []struct {
				Name         string `json:"name"`
				IsLts        bool   `json:"isLts"`
				IsMaintained bool   `json:"isMaintained"`
				EolFrom      string `json:"eolFrom"`
				Latest       struct {
					Name string `json:"name"`
				} `json:"latest"`
			} `json:"releases"`
		} `json:"result"`
	}
	if err := getJSON(ctx, "https://endoflife.date/api/v1/products/"+url.PathEscape(product), &payload); err != nil {
		return nil, fmt.Errorf("fetch %s releases: %w", product, err)
	}
	var out []Release
	for _, r := range payload.Result.Releases {
		if r.IsMaintained {
			out = append(out, Release{Cycle: r.Name, LTS: r.IsLts, Latest: r.Latest.Name, EOL: r.EolFrom})
		}
	}
	releasesMu.Lock()
	releasesCache[product] = out
	releasesMu.Unlock()
	return out, nil
}
