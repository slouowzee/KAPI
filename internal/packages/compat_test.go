package packages

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckCompat(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/p2/spatie/laravel-data.json":
			_, _ = w.Write([]byte(`{"packages":{"spatie/laravel-data":[
				{"version":"5.0.0-beta","require":{"laravel/framework":"^14.0"}},
				{"version":"4.2.0","require":{"php":"^8.3","laravel/framework":"^13.0"}},
				{"version":"4.1.0"},
				{"version":"3.9.0","require":{"php":"^8.2","laravel/framework":"^12.0|^13.0"}}]}}`))
		case "/p2/filament/filament.json":
			_, _ = w.Write([]byte(`{"packages":{"filament/filament":[
				{"version":"v4.0.0","require":{"illuminate/support":"^12.0|^13.0","symfony/polyfill-php84":"^1.30"}}]}}`))
		case "/next-auth":
			_, _ = w.Write([]byte(`{"dist-tags":{"latest":"5.1.0"},"versions":{
				"6.0.0-rc.1":{"peerDependencies":{"next":"^17"}},
				"5.1.0":{"peerDependencies":{"next":"^16"}},
				"4.24.0":{"peerDependencies":{"next":"^14 || ^15 || ^16"}},
				"4.0.0":{"peerDependencies":{"next":"^12"}}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	redirectTo(t, ts)

	tests := []struct {
		name  string
		pkg   string
		isPhp bool
		core  map[string]string
		want  Compat
	}{
		{name: "php latest ok", pkg: "spatie/laravel-data", isPhp: true, core: map[string]string{"laravel/framework": "13.46.0"}, want: Compat{OK: true}},
		{name: "php older cycle gets a suggestion", pkg: "spatie/laravel-data", isPhp: true, core: map[string]string{"laravel/framework": "12.77.0"},
			want: Compat{Core: "laravel/framework", Constraint: "^13.0", Suggest: "3.9.0"}},
		{name: "php no compatible release", pkg: "spatie/laravel-data", isPhp: true, core: map[string]string{"laravel/framework": "10.0.0"},
			want: Compat{Core: "laravel/framework", Constraint: "^13.0"}},
		{name: "npm peer ok", pkg: "next-auth", core: map[string]string{"next": "16.5.1"}, want: Compat{OK: true}},
		{name: "npm older cycle", pkg: "next-auth", core: map[string]string{"next": "15.5.29"},
			want: Compat{Core: "next", Constraint: "^16", Suggest: "4.24.0"}},
		{name: "vendor prefix covers components", pkg: "filament/filament", isPhp: true, core: map[string]string{"illuminate/": "11.57.2"},
			want: Compat{Core: "illuminate/support", Constraint: "^12.0|^13.0"}},
		{name: "vendor prefix accepts a supported cycle", pkg: "filament/filament", isPhp: true, core: map[string]string{"illuminate/": "12.77.0"}, want: Compat{OK: true}},
		{name: "unrelated core is ignored", pkg: "next-auth", core: map[string]string{"react": "17.0.0"}, want: Compat{OK: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CheckCompat(context.Background(), tt.pkg, tt.isPhp, tt.core)
			if err != nil || got != tt.want {
				t.Errorf("CheckCompat = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}
