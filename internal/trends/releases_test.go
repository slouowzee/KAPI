package trends

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
)

func TestReleases_MaintainedOnlyAndCached(t *testing.T) {
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/v1/products/symfony" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"result":{"releases":[
			{"name":"8.2","isLts":false,"isMaintained":true,"eolFrom":"2027-07-31","latest":{"name":"8.2.1"}},
			{"name":"8.0","isLts":false,"isMaintained":false,"eolFrom":"2026-07-31","latest":{"name":"8.0.16"}},
			{"name":"7.4","isLts":true,"isMaintained":true,"eolFrom":"2029-11-30","latest":{"name":"7.4.26"}}]}}`))
	}))
	defer ts.Close()
	redirectTo(t, ts)
	t.Cleanup(func() { releasesCache = map[string][]Release{} })

	want := []Release{
		{Cycle: "8.2", Latest: "8.2.1", EOL: "2027-07-31"},
		{Cycle: "7.4", LTS: true, Latest: "7.4.26", EOL: "2029-11-30"},
	}
	for range 2 {
		got, err := Releases(context.Background(), "symfony")
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Releases = %+v, %v", got, err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1 (cached)", calls.Load())
	}
}

func TestReleases_ErrorIsNotCached(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer ts.Close()
	redirectTo(t, ts)
	t.Cleanup(func() { releasesCache = map[string][]Release{} })

	if _, err := Releases(context.Background(), "laravel"); err == nil {
		t.Fatal("want an error")
	}
	if _, ok := releasesCache["laravel"]; ok {
		t.Error("errors must not be cached")
	}
}
