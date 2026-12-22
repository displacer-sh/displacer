package engine

import "testing"

func TestGoArch_Names_AsGoNamesThem(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"x86_64":  "amd64",
		"aarch64": "arm64",
		"arm64":   "arm64",
		"amd64":   "amd64",
		"s390x":   "s390x",
		"":        "",
	} {
		if got := GoArch(in); got != want {
			t.Errorf("GoArch(%q) = %q; want %q", in, got, want)
		}
	}
}
