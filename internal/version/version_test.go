package version

import "testing"

func TestValid_Forms_Reported(t *testing.T) {
	t.Parallel()
	tests := []struct {
		v    string
		want bool
	}{
		{"1.4.2", true},
		{"v1.4.2", true},
		{"0.1.1-dev.4+gabc1234", true},
		{"0.1.1-dev.4+gabc1234.dirty", true},
		{"0.0.0-dev", true},
		{"1.4", false},
		{"v1", false},
		{"dev", false},
		{"", false},
		{"1.4.2.7", false},
	}
	for _, tt := range tests {
		if got := Valid(tt.v); got != tt.want {
			t.Errorf("Valid(%q) = %v, want %v", tt.v, got, tt.want)
		}
	}
}

func TestCompare_Pairs_SemverOrder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b string
		want int
	}{
		{"1.4.2", "1.4.2", 0},
		{"v1.4.2", "1.4.2", 0},
		{"1.4.2", "1.4.10", -1},
		{"1.10.0", "1.9.9", 1},
		{"0.2.0-rc.1", "0.2.0", -1},
		{"0.2.0-rc.1", "0.2.0-rc.1.dev.3", -1},
		{"0.1.1-dev.4+gabc", "0.1.0", 1},
		{"0.1.1-dev.4+gabc", "0.1.1-dev.4+gdef", 0}, // build metadata doesn't count
		{"0.1.1-dev.4", "0.1.1-dev.10", -1},
		{"0.0.0-dev.12+gabc", "0.1.0", -1},
		{"dev", "0.0.1", -1},
		{"dev", "nonsense", 0},
	}
	for _, tt := range tests {
		if got := Compare(tt.a, tt.b); got != tt.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestIsRelease_Forms_OnlyPlainXYZ(t *testing.T) {
	t.Parallel()
	tests := []struct {
		v    string
		want bool
	}{
		{"0.1.0", true},
		{"v2.3.4", true},
		{"0.1.0-rc.1", false},
		{"0.1.1-dev.4+gabc1234", false},
		{"0.1.0+meta", false},
		{"0.0.0-dev", false},
		{"dev", false},
	}
	for _, tt := range tests {
		if got := IsRelease(tt.v); got != tt.want {
			t.Errorf("IsRelease(%q) = %v, want %v", tt.v, got, tt.want)
		}
	}
}

func TestParse_LeadingV_Dropped(t *testing.T) {
	t.Parallel()
	if got, ok := Parse("v1.2.3-rc.1"); !ok || got != "1.2.3-rc.1" {
		t.Errorf("Parse = %q, %v", got, ok)
	}
	if _, ok := Parse("1.2"); ok {
		t.Error("Parse(1.2) ok, want not")
	}
}

// TestString_Stamped_VersionCommitDate sets the package's build stamp, so
// it doesn't run in parallel.
func TestString_Stamped_VersionCommitDate(t *testing.T) {
	defer func(v, c, d string) { Version, Commit, BuildDate = v, c, d }(Version, Commit, BuildDate)
	Version, Commit, BuildDate = "0.1.0", "abc1234", "2026-12-13T00:00:00Z"
	if got, want := String(), "0.1.0 (abc1234, 2026-12-13T00:00:00Z)"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}
