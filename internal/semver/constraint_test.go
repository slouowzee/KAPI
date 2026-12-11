package semver

import "testing"

func TestSatisfies(t *testing.T) {
	tests := []struct {
		version, constraint string
		composer            bool
		want, ok            bool
	}{
		{"8.3.12", "^8.2", true, true, true},
		{"8.1.29", "^8.2", true, false, true},
		{"9.0.0", "^8.2", true, false, true},
		{"8.4.0", ">=8.2", true, true, true},
		{"8.1.0", ">=8.2", true, false, true},
		{"8.2.5", ">=8.1 <8.3", true, true, true},
		{"8.3.0", ">=8.1,<8.3", true, false, true},
		{"7.4.33", "^7.4 || ^8.0", true, true, true},
		{"8.1.0", "^7.2.5|^8.0", true, true, true},
		{"8.5.0", "~8.2", true, true, true},   // composer: >=8.2 <9
		{"8.5.0", "~8.2", false, false, true}, // npm: >=8.2 <8.3
		{"8.2.9", "~8.2.1", true, true, true},
		{"8.3.0", "8.2.*", true, false, true},
		{"8.2.4", "7.4.x-dev || 8.2.x-dev", true, true, true},
		{"v20.11.1", ">=20.9.0", false, true, true},
		{"18.19.0", ">=20.9.0", false, false, true},
		{"18.19.0", "^18.18.0 || ^19.8.0 || >= 20.0.0", false, true, true},
		{"19.0.0", "^18.18.0 || ^19.8.0 || >= 20.0.0", false, false, true},
		{"22.1.0", ">= 20", false, true, true},
		{"0.3.1", "^0.2", false, false, true},
		{"0.2.9", "^0.2", false, true, true},
		{"16.0.0", "14 - 16", false, true, true},
		{"17.0.0", "14 - 16", false, false, true},
		{"5.0.0", "*", false, true, true},
		{"8.3.0", "8", true, true, true},
		{"8.3.0", "dev-main", true, false, false},
		{"garbage", "^8.2", true, false, false},
	}
	for _, tt := range tests {
		got, ok := Satisfies(tt.version, tt.constraint, tt.composer)
		if got != tt.want || ok != tt.ok {
			t.Errorf("Satisfies(%q, %q, composer=%v) = %v, %v; want %v, %v", tt.version, tt.constraint, tt.composer, got, ok, tt.want, tt.ok)
		}
	}
}
