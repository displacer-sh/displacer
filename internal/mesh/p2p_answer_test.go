package mesh

import (
	"encoding/json"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/tunnel"
)

// TestAnswer_TooManyOffersFromOneNode_Refused sends one node's offers
// faster than they finish: past maxAnswering the next is refused, so a
// node can't make this one hold any number of ICE agents. Another node's
// offer is still answered.
func TestAnswer_TooManyOffersFromOneNode_Refused(t *testing.T) {
	m := New(t.Context(), Config{Name: "b", Loopback: true})
	t.Cleanup(m.Close)
	other := New(t.Context(), Config{Name: "a", Loopback: true})
	t.Cleanup(other.Close)
	ag, theirs, err := other.offer(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ag.Close() })
	params, err := json.Marshal(theirs)
	if err != nil {
		t.Fatal(err)
	}
	a := &tunnel.Peer{Name: "a"}
	for i := range maxAnswering {
		if _, err := m.answer(a, params); err != nil {
			t.Fatalf("offer %d: %v", i, err)
		}
	}
	if _, err := m.answer(a, params); err == nil || !strings.Contains(err.Error(), "already answering") {
		t.Fatalf("offer past the limit = %v, want refused", err)
	}
	if _, err := m.answer(&tunnel.Peer{Name: "c"}, params); err != nil {
		t.Fatalf("another node's offer: %v", err)
	}
}
