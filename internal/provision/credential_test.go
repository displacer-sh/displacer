package provision

import (
	"strings"
	"testing"
	"time"
)

const root = "0123456789abcdef0123456789abcdef"

func TestCredential_RoundTrip_SameCredential(t *testing.T) {
	t.Parallel()
	c, err := New(root, time.Date(2026, 12, 15, 10, 0, 0, 500, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(c.String())
	if err != nil {
		t.Fatal(err)
	}
	if got != c {
		t.Errorf("Parse(String()) = %+v, want %+v", got, c)
	}
	if other, _ := New(root, c.Expires); other.Code == c.Code {
		t.Error("two credentials share a code")
	}
}

func TestParse_Inputs_AcceptedOrRefused(t *testing.T) {
	t.Parallel()
	good, _ := New(root, time.Unix(1_800_000_000, 0))
	parts := strings.Split(good.String(), ".")
	with := func(i int, v string) string {
		p := append([]string(nil), parts...)
		p[i] = v
		return strings.Join(p, ".")
	}
	tests := []struct {
		name, in string
		ok       bool
	}{
		{"valid", good.String(), true},
		{"valid with spaces around", " " + good.String() + "\n", true},
		{"empty", "", false},
		{"another format", with(0, "dxp2"), false},
		{"too few parts", strings.Join(parts[:3], "."), false},
		{"bad root", with(1, "ROOT"), false},
		{"bad expiry", with(2, "soon"), false},
		{"zero expiry", with(2, "0"), false},
		{"short code", with(3, "abc"), false},
		{"code not base64url", with(3, strings.Repeat("!", 43)), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Parse(tt.in)
			if (err == nil) != tt.ok {
				t.Errorf("Parse(%q) err = %v, want ok=%v", tt.in, err, tt.ok)
			}
		})
	}
}

func TestCredential_Expired_AtAndAfterExpiry(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_800_000_000, 0)
	c := Credential{Root: root, Expires: at}
	tests := []struct {
		name string
		now  time.Time
		want bool
	}{
		{"before", at.Add(-time.Second), false},
		{"at", at, true},
		{"after", at.Add(time.Hour), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := c.Expired(tt.now); got != tt.want {
				t.Errorf("Expired = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNew_BadRoot_Refused(t *testing.T) {
	t.Parallel()
	if _, err := New("not-a-key", time.Now()); err == nil {
		t.Error("made a credential for a bad root key ID")
	}
}
