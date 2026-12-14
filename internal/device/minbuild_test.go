package device

import (
	"strings"
	"testing"
)

func TestSetMinBuild_SoloTeam_RenewalFollowsIt(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	ctx := t.Context()
	d.o.Build = "1.4.0"

	if err := d.SetMinBuild(ctx, "1.5.0"); err == nil || !strings.Contains(err.Error(), "1.5.0 or newer") {
		t.Fatalf("SetMinBuild above this device = %v, want a refusal", err)
	}
	if err := d.SetMinBuild(ctx, "v1.4.0"); err == nil {
		t.Fatal("SetMinBuild took a version that isn't a release number")
	}
	if err := d.SetMinBuild(ctx, "1.4.0"); err != nil {
		t.Fatalf("SetMinBuild = %v", err)
	}
	s, err := d.Summary()
	if err != nil {
		t.Fatal(err)
	}
	if s.MinBuild != "1.4.0" || s.Build != "1.4.0" || s.Blocked != "" {
		t.Errorf("summary = %+v", s)
	}
	if _, err := d.RenewCert(ctx); err != nil {
		t.Fatalf("RenewCert at the minimum = %v", err)
	}

	d.o.Build = "1.3.9"
	if _, err := d.RenewCert(ctx); err == nil || !strings.Contains(err.Error(), "this device runs displacer 1.3.9, and this team needs 1.4.0 or newer") {
		t.Fatalf("RenewCert below the minimum = %v, want a refusal naming both versions", err)
	}

	d.o.Build = "1.4.0"
	if err := d.SetMinBuild(ctx, ""); err != nil {
		t.Fatalf("SetMinBuild clear = %v", err)
	}
	d.o.Build = "dev"
	if _, err := d.RenewCert(ctx); err != nil {
		t.Fatalf("RenewCert with no minimum = %v", err)
	}
}
