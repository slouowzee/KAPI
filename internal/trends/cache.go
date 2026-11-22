package trends

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// cacheTTL bounds how stale the shown stats can be. Downloads and stars move
// slowly, and reusing them across launches spares the GitHub rate limit.
const cacheTTL = 6 * time.Hour

type cacheEntry struct {
	Downloads int64     `json:"downloads,omitempty"`
	Version   string    `json:"version,omitempty"`
	Stars     int64     `json:"stars,omitempty"`
	FetchedAt time.Time `json:"fetched_at"`
}

var (
	cacheMu sync.Mutex
	cache   map[string]cacheEntry // nil until read from disk
)

// cacheFile returns where the cache persists, or "" to keep it in memory
// only. It is a variable so this package's tests can point it at a temp dir.
var cacheFile = defaultCacheFile

func defaultCacheFile() string {
	// NOTE: tests of other packages stub HTTP and would otherwise read the
	// developer's cache and write fake stats into it.
	if testing.Testing() {
		return ""
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "kapi", "trends.json")
}

func cacheGet(key string) (cacheEntry, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	loadCacheLocked()
	e, ok := cache[key]
	if !ok || time.Since(e.FetchedAt) >= cacheTTL {
		return cacheEntry{}, false
	}
	return e, true
}

func cachePut(key string, e cacheEntry) {
	e.FetchedAt = time.Now()
	cacheMu.Lock()
	defer cacheMu.Unlock()
	loadCacheLocked()
	cache[key] = e
	saveCacheLocked()
}

func loadCacheLocked() {
	if cache != nil {
		return
	}
	cache = map[string]cacheEntry{}
	path := cacheFile()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if err := json.Unmarshal(data, &cache); err != nil {
		cache = map[string]cacheEntry{}
	}
}

// saveCacheLocked is best effort: a cache that cannot be written only costs
// a refetch on the next launch.
// ponytail: rewrites the whole file on each put and the last kapi process to
// write wins; fine for a few hundred small entries.
func saveCacheLocked() {
	path := cacheFile()
	if path == "" {
		return
	}
	for k, e := range cache {
		if time.Since(e.FetchedAt) >= cacheTTL {
			delete(cache, k)
		}
	}
	data, err := json.Marshal(cache)
	if err != nil {
		return
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "trends-*.json")
	if err != nil {
		return
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), path) != nil {
		_ = os.Remove(tmp.Name())
	}
}
