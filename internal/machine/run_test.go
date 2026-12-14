package machine

import (
	"context"
	"slices"
	"testing"
	"time"

	"displacer.sh/displacer/internal/trust"
)

// run runs m with fx and no control plane until the test ends.
func run(t *testing.T, m *Machine, fx Effects) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { m.Run(ctx, fx, nil); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

// waitFor polls cond for up to 5 seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestRun_Revocations_DisconnectAndPurge(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		record func(f *team) trust.Record
		purged func(f *team) []string
		cut    func(f *team) []string
	}{
		{"person removed: their devices cut, their things purged",
			func(f *team) trust.Record {
				return f.add(f.admin, trust.KindPersonRemove, trust.PersonRemoveBody{ID: f.member})
			},
			func(f *team) []string { return []string{f.member[:12]} },
			func(f *team) []string { return []string{f.memDev.tls.Fingerprint} }},
		{"device revoked: cut only",
			func(f *team) trust.Record {
				return f.add(f.admin, trust.KindDeviceRevoke, trust.DeviceRevokeBody{ID: f.viewDev.id})
			},
			func(*team) []string { return nil },
			func(f *team) []string { return []string{f.viewDev.tls.Fingerprint} }},
		{"tags changed: nothing",
			func(f *team) trust.Record {
				return f.add(f.admin, trust.KindMachineTags, trust.MachineTagsBody{Name: "devbox", Tags: []string{"gpu"}})
			},
			func(*team) []string { return nil },
			func(*team) []string { return nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newTeam(t)
			s := enrolledAs(t, f, "devbox")
			fx := &effects{}
			run(t, s.m, fx)
			r := tt.record(f)
			if _, err := s.m.Log().Add([]trust.Record{r}); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the record acted on", func() bool {
				s.m.mu.Lock()
				defer s.m.mu.Unlock()
				return s.m.tf.Acted == r.Seq
			})
			purged, cut := fx.got()
			if !slices.Equal(purged, tt.purged(f)) || !slices.Equal(cut, tt.cut(f)) {
				t.Errorf("purged %v cut %v; want %v %v", purged, cut, tt.purged(f), tt.cut(f))
			}
		})
	}
}

// TestRun_Restart_ReappliesUnacted checks that records that arrived while
// nothing acted on them (a restart in between) are acted on at the next
// start. A purge that fails is retried then too, and not lost.
func TestRun_Restart_ReappliesUnacted(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s := enrolledAs(t, f, "devbox")
	r := f.add(f.admin, trust.KindPersonRemove, trust.PersonRemoveBody{ID: f.member})
	if _, err := s.m.Log().Add([]trust.Record{r}); err != nil {
		t.Fatal(err)
	}

	failing := &effects{fail: true}
	first, err := Open(Options{Dir: s.dir, Name: "devbox", TLS: s.id.Fingerprint, Log: discard})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { first.Run(ctx, failing, nil); close(done) }()
	waitFor(t, "the purge queued", func() bool {
		first.mu.Lock()
		defer first.mu.Unlock()
		return first.tf.Acted == r.Seq && len(first.tf.Purge) == 1
	})
	cancel()
	<-done
	first.Close()

	again, err := Open(Options{Dir: s.dir, Name: "devbox", TLS: s.id.Fingerprint, Log: discard})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	fx := &effects{}
	run(t, again, fx)
	waitFor(t, "the purge retried", func() bool {
		purged, _ := fx.got()
		return slices.Equal(purged, []string{f.member[:12]})
	})
}
