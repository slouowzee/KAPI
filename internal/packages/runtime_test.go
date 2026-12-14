package packages

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPHPRequirement(t *testing.T) {
	// NOTE: minified p2: entries only carry the fields that changed.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"packages":{"laravel/laravel":[
			{"version":"v13.0.0-beta1","require":{"php":"^8.4"}},
			{"version":"v13.11.0","require":{"php":"^8.3"}},
			{"version":"v13.10.0"},
			{"version":"v12.9.0","require":{"php":"^8.2"}},
			{"version":"v12.0.0","require":"__unset"}]}}`))
	}))
	defer ts.Close()
	redirectTo(t, ts)

	tests := map[string]string{"": "^8.3", "13": "^8.3", "12": "^8.2", "99": "^8.3"}
	for cycle, want := range tests {
		got, err := PHPRequirement(context.Background(), "laravel/laravel", cycle)
		if err != nil || got != want {
			t.Errorf("cycle %q: %q, %v; want %q", cycle, got, err, want)
		}
	}
}

func TestNodeRequirement(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/next/15.5.29" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"version":"15.5.29","engines":{"node":"^18.18.0 || ^19.8.0 || >= 20.0.0"}}`))
	}))
	defer ts.Close()
	redirectTo(t, ts)

	got, err := NodeRequirement(context.Background(), "next", "15.5.29")
	if err != nil || got != "^18.18.0 || ^19.8.0 || >= 20.0.0" {
		t.Errorf("NodeRequirement = %q, %v", got, err)
	}
}
