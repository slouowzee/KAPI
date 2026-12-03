package trends

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// useTempCache persists the cache in a temp file and starts from an empty
// in-memory cache, as on a fresh launch.
func useTempCache(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kapi", "trends.json")
	origFile, origCache := cacheFile, cache
	cacheFile = func() string { return path }
	cache = nil
	t.Cleanup(func() {
		cacheMu.Lock()
		cacheFile, cache = origFile, origCache
		cacheMu.Unlock()
	})
	return path
}

func TestCache_PersistsAcrossLaunches(t *testing.T) {
	useTempCache(t)
	cachePut("npm:a", cacheEntry{Downloads: 10, Version: "1.0.0"})

	cache = nil // next launch
	e, ok := cacheGet("npm:a")
	if !ok || e.Downloads != 10 || e.Version != "1.0.0" {
		t.Fatalf("cacheGet = (%+v, %v), want the saved entry", e, ok)
	}
}

func TestCache_ExpiredEntries(t *testing.T) {
	path := useTempCache(t)
	old := map[string]cacheEntry{"stars:old": {Stars: 5, FetchedAt: time.Now().Add(-cacheTTL - time.Minute)}}
	data, _ := json.Marshal(old)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, ok := cacheGet("stars:old"); ok {
		t.Error("expired entry returned")
	}

	cachePut("stars:new", cacheEntry{Stars: 1})
	saved, _ := os.ReadFile(path)
	var onDisk map[string]cacheEntry
	if err := json.Unmarshal(saved, &onDisk); err != nil {
		t.Fatal(err)
	}
	if _, ok := onDisk["stars:old"]; ok {
		t.Error("expired entry not pruned on save")
	}
	if _, ok := onDisk["stars:new"]; !ok {
		t.Error("new entry not saved")
	}
}

func TestCache_CorruptFileIsIgnored(t *testing.T) {
	path := useTempCache(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := cacheGet("npm:a"); ok {
		t.Error("hit from a corrupt file")
	}
	cachePut("npm:a", cacheEntry{Downloads: 1})
	if e, ok := cacheGet("npm:a"); !ok || e.Downloads != 1 {
		t.Errorf("cache unusable after a corrupt file: (%+v, %v)", e, ok)
	}
}

func TestFetch_UsesCacheOnNextLaunch(t *testing.T) {
	useTempCache(t)
	const pkg, repo = "cached-pkg", "owner/cached-repo"

	calls := 0
	fail := false
	mux := http.NewServeMux()
	mux.HandleFunc("/downloads/point/last-week/"+pkg, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"downloads": int64(500)})
	})
	mux.HandleFunc("/"+pkg+"/latest", func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(map[string]any{"version": "2.0.0"})
	})
	mux.HandleFunc("/repos/"+repo, func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(map[string]any{"stargazers_count": int64(9)})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	redirectTo(t, ts)

	first := Fetch(context.Background(), pkg, "", repo, "")
	if first.Err != nil || calls != 3 {
		t.Fatalf("first Fetch: err %v, %d calls, want nil and 3", first.Err, calls)
	}

	cache = nil // next launch
	fail = true
	second := Fetch(context.Background(), pkg, "", repo, "")
	if calls != 3 {
		t.Errorf("second Fetch made %d HTTP calls, want 0", calls-3)
	}
	if second != first {
		t.Errorf("second Fetch = %+v, want %+v", second, first)
	}
}

func TestFetch_DoesNotCacheErrors(t *testing.T) {
	useTempCache(t)
	const pkg = "failing-pkg"

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()
	redirectTo(t, ts)

	if stats := Fetch(context.Background(), pkg, "", "", ""); stats.Err == nil {
		t.Fatal("expected an error")
	}
	if _, ok := cacheGet("npm:" + pkg); ok {
		t.Error("failed fetch was cached")
	}
}
