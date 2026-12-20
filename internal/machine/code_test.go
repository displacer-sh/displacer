package machine

import "testing"

func TestNewCode_ManyCodes_NeverLookLikeAFlag(t *testing.T) {
	for range 4000 {
		if c := newCode(); c[0] == '-' || len(c) != 22 {
			t.Fatalf("code %q", c)
		}
	}
}
