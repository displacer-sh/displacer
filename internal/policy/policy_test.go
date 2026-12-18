package policy

import (
	"slices"
	"testing"
)

func TestCapabilitiesRoles_Lists_FixedOrderAndKnown(t *testing.T) {
	t.Parallel()
	if got, want := Capabilities(), []string{Run, Logs, Exec, Ports, Deploy, Host}; !slices.Equal(got, want) {
		t.Fatalf("Capabilities = %v, want %v", got, want)
	}
	if got, want := Roles(), []string{Owner, Admin, Member, Viewer}; !slices.Equal(got, want) {
		t.Fatalf("Roles = %v, want %v", got, want)
	}
	for _, c := range Capabilities() {
		if !isCapability(c) {
			t.Errorf("isCapability(%q) = false", c)
		}
	}
	for _, r := range Roles() {
		if !isRole(r) {
			t.Errorf("isRole(%q) = false", r)
		}
	}
	if isCapability("fly") || isRole("boss") {
		t.Error("unknown capability or role accepted")
	}
}
