package daemon

import "testing"

func TestRefusedCert_Failures_OnlyRefusals(t *testing.T) {
	t.Parallel()
	for err, want := range map[string]bool{
		// What a machine answers when an expired certificate isn't shown.
		"unauthorized: bad token, or a node this one hasn't been introduced to": true,
		"invalid certificate: expired at 2026-12-24T20:15:38Z":                  true,
		"credential is not a team certificate":                                  true,
		"node hub is not connected":                                             false,
		"dial tcp 192.0.2.1:7443: connect: no route to host":                    false,
		"EOF": false,
	} {
		if got := refusedCert(err); got != want {
			t.Errorf("refusedCert(%q) = %v, want %v", err, got, want)
		}
	}
}
