package device

import (
	"strings"
	"testing"
)

func TestInviteToken_RoundTrip_WholeLineOrAlone(t *testing.T) {
	t.Parallel()
	in := InviteToken{Code: "0123456789abcdef0123456789abcdef:Zx8abc", Control: "hub:ctl", ControlFP: "9a1e",
		Hub: &HubPass{Addr: "hub.acme.dev:7443", Fingerprint: "77bb", Token: "c0ffee"}}
	tok := in.String()
	if !strings.HasPrefix(tok, InvitePrefix) || strings.ContainsAny(tok, " \n+/=") {
		t.Fatalf("token %q isn't one pasteable word", tok)
	}
	for _, s := range []string{tok, "  " + tok + "\n", "displacer join " + tok} {
		got, err := ParseInviteToken(s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		if got.Code != in.Code || got.Control != in.Control || got.ControlFP != in.ControlFP || *got.Hub != *in.Hub {
			t.Errorf("parse %q = %+v", s, got)
		}
	}
}

func TestParseInviteToken_Broken_Refused(t *testing.T) {
	t.Parallel()
	good := InviteToken{Code: "0123456789abcdef0123456789abcdef:Zx8abc", Control: "ctl.acme.dev:7444", ControlFP: "9a1e"}
	tests := []struct {
		name string
		in   string
	}{
		{"no token", "0123456789abcdef0123456789abcdef:Zx8abc"},
		{"cut short", good.String()[:20]},
		{"no control plane", InviteToken{Code: good.Code}.String()},
		{"bad code", InviteToken{Code: "nope", Control: "ctl:7444"}.String()},
		{"hub control plane without the hub", InviteToken{Code: good.Code, Control: "hub:ctl", ControlFP: "9a1e"}.String()},
		{"hub pass without a fingerprint", InviteToken{Code: good.Code, Control: "ctl:7444",
			Hub: &HubPass{Addr: "hub:7443", Token: "x"}}.String()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseInviteToken(tt.in); err == nil {
				t.Errorf("parsed %q", tt.in)
			}
		})
	}
	if _, err := ParseInviteToken(good.String()); err != nil {
		t.Errorf("the good one: %v", err)
	}
}

func TestParseInvite_OlderCommand_Read(t *testing.T) {
	t.Parallel()
	code := "0123456789abcdef0123456789abcdef:Zx8abc"
	tests := []struct {
		name, in, control, fp string
		ok                    bool
	}{
		{"whole line", "displacer join " + code + " --control ctl.acme.dev:7444 --control-fp 9a1e", "ctl.acme.dev:7444", "9a1e", true},
		{"equals", code + " --control=hub:ctl --control-fp=9a1e", "hub:ctl", "9a1e", true},
		{"no control plane", code, "", "", false},
		{"hub without fingerprint", code + " --control hub:ctl", "", "", false},
		{"flag without value", code + " --control", "", "", false},
		{"nothing", "hello", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseInvite(tt.in)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v, want ok %v", err, tt.ok)
			}
			if tt.ok && (got.Code != code || got.Control != tt.control || got.ControlFP != tt.fp || got.Hub != nil) {
				t.Errorf("got %+v", got)
			}
		})
	}
}
