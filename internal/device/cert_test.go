package device

import (
	"testing"
	"time"
)

// A monotonic reading stops while a laptop sleeps, so comparing against one
// would renew late, after the certificate expired.
func TestRenewCert_IssuedAt_HasNoMonotonicReading(t *testing.T) {
	d := soloDevice(t, nil)
	if _, err := d.RenewCert(t.Context()); err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	at := d.certAt
	d.mu.Unlock()
	// == compares the monotonic reading too, which Equal ignores.
	if at != at.Round(0) {
		t.Errorf("certAt %v keeps a monotonic reading", at)
	}
}

func TestRenewDue_WallClock_FromHalfItsLife(t *testing.T) {
	d := soloDevice(t, nil)
	cert, err := d.RenewCert(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	at := d.certAt
	d.mu.Unlock()
	life := cert.NotAfter.Sub(at)
	for _, tt := range []struct {
		name string
		now  time.Time
		want bool
	}{
		{"new", at, false},
		{"just before half", at.Add(life/2 - time.Minute), false},
		{"half", at.Add(life/2 + time.Minute), true},
		{"expired while asleep", cert.NotAfter.Add(48 * time.Hour), true},
	} {
		if got := d.renewDue(tt.now); got != tt.want {
			t.Errorf("%s: renewDue = %v, want %v", tt.name, got, tt.want)
		}
	}
}
