package node

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckPull_OwnerNamespaces_RefusedOnOwnedRuntime(t *testing.T) {
	owned := New(nil, "devbox", nil, Options{Owned: true})
	laptop := New(nil, "laptop", nil, Options{})
	tests := []struct {
		image     string
		wantOwned bool // refused on an agent
	}{
		{"1a2b3c4d5e6f/displacer-demo-api:dev", true},
		{"docker.io/1a2b3c4d5e6f/x", true},
		{"index.docker.io/1a2b3c4d5e6f/x:1", true},
		{"postgres:17", false},
		{"myorg/api:dev", false},
		{"ghcr.io/1a2b3c4d5e6f/x", false}, // another registry: not an owner's tag here
		{"1a2b3c4d5e6g/x", false},         // not hex
		{"1a2b3c4d5e6f0/x", false},        // too long
		{"localhost:5000/1a2b3c4d5e6f/x", false},
	}
	for _, tt := range tests {
		if got := owned.checkPull(tt.image) != nil; got != tt.wantOwned {
			t.Errorf("owned checkPull(%q) refused = %v, want %v", tt.image, got, tt.wantOwned)
		}
		if err := laptop.checkPull(tt.image); err != nil {
			t.Errorf("a laptop refused %q: %v", tt.image, err)
		}
	}
}

// One owner asking for a slow pull holds one slot, not the queue: another
// owner still pulls, and the first can't take a second slot.
func TestPullSlot_ManyOwners_OneCantHoldTheQueue(t *testing.T) {
	var b warmBook
	ctx := context.Background()
	short := func() context.Context {
		c, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		t.Cleanup(cancel)
		return c
	}
	bobsSlow, err := b.pullSlot(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.pullSlot(short(), "bob"); err == nil {
		t.Error("bob took a second slot")
	}
	alices, err := b.pullSlot(short(), "alice")
	if err != nil {
		t.Fatalf("alice waited behind bob: %v", err)
	}
	if _, err := b.pullSlot(short(), "carol"); err == nil {
		t.Errorf("more than %d pulls at once", warmPulls)
	}
	alices()
	carols, err := b.pullSlot(short(), "carol")
	if err != nil {
		t.Fatalf("carol didn't get alice's slot: %v", err)
	}
	carols()
	bobsSlow()
}

// A warmed image wanted again after pruning looked at it (a service about
// to start from it) isn't removed.
func TestPruneImage_WantedSinceLooking_Kept(t *testing.T) {
	r := New(nil, "devbox", nil, Options{Images: ImageCache{Book: filepath.Join(t.TempDir(), "warmed.json")}})
	r.touchImage("postgres:17", true)
	removed, err := r.pruneImage(context.Background(), "postgres:17") // no Docker: it must not get that far
	if removed || err != nil {
		t.Errorf("pruneImage = %v, %v; want kept", removed, err)
	}
}

func TestTouchImage_Aliases_ShareOneEntry(t *testing.T) {
	r := New(nil, "devbox", nil, Options{Images: ImageCache{Book: filepath.Join(t.TempDir(), "warmed.json")}})
	r.touchImage("docker.io/library/postgres", true)
	before := r.warm.images["postgres:latest"].Used
	time.Sleep(2 * time.Millisecond)
	r.touchImage("postgres", false) // a service runs it under its short name
	if len(r.warm.images) != 1 || !r.warm.images["postgres:latest"].Used.After(before) {
		t.Errorf("book = %+v, want one postgres:latest, used again", r.warm.images)
	}
}
