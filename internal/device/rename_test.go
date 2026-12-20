package device

import (
	"strings"
	"testing"
)

// TestRename_MinBuild_RefusedUntilEveryoneReadsIt checks that an admin can
// rename the team only once the team's minimum build reads team.name
// records, and that the summary then shows the new name.
func TestRename_MinBuild_RefusedUntilEveryoneReadsIt(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	ctx := t.Context()
	d.o.Build = "0.4.0"

	if err := d.Rename(ctx, "acme-labs"); err == nil || !strings.Contains(err.Error(), "min-build 0.4.0") {
		t.Fatalf("Rename with no minimum build = %v, want a refusal naming the fix", err)
	}
	if err := d.SetMinBuild(ctx, "0.4.0"); err != nil {
		t.Fatal(err)
	}
	if err := d.Rename(ctx, ""); err == nil {
		t.Fatal("Rename took an empty name")
	}
	if err := d.Rename(ctx, "acme-labs"); err != nil {
		t.Fatalf("Rename = %v", err)
	}
	s, err := d.Summary()
	if err != nil || s.Name != "acme-labs" {
		t.Fatalf("Summary = %+v, %v", s, err)
	}
	if err := d.Rename(ctx, "acme-labs"); err == nil || !strings.Contains(err.Error(), "already named") {
		t.Fatalf("Rename to the same name = %v, want a refusal", err)
	}
	st, err := d.State()
	if err != nil || st.FoundingName() == "acme-labs" {
		t.Fatalf("FoundingName = %q, %v: a rename changed it", st.FoundingName(), err)
	}
}
