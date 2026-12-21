package device

import (
	"context"
	"testing"
	"time"
)

// An admin may approve a join before the person's laptop asks how it went
// (`displacer join` starts the join, then waits for it). The join finishes
// on its own meanwhile, and WaitJoin still gives its outcome.
func TestWaitJoin_ApprovedBeforeWaiting_ReturnsTheTeam(t *testing.T) {
	t.Parallel()
	admin, ref := remoteTeam(t)
	inv, err := admin.Invite(t.Context(), "mel@acme.dev", "Mel", "")
	if err != nil {
		t.Fatal(err)
	}
	mel := meshDevice(t, "mel-mbp")
	if _, err := mel.StartJoin(t.Context(), inv.Code, ref); err != nil {
		t.Fatal(err)
	}
	approveOne(t, admin)
	deadline := time.Now().Add(20 * time.Second)
	for !mel.InTeam() {
		if time.Now().After(deadline) {
			t.Fatal("the join never finished")
		}
		time.Sleep(20 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	tf, err := mel.WaitJoin(ctx)
	if err != nil {
		t.Fatalf("WaitJoin after the join finished: %v", err)
	}
	if want, _ := admin.Team(); tf.Team != want.Team {
		t.Errorf("joined %+v; want team %s", tf, want.Team)
	}
}
