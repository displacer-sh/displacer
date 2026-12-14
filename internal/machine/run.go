package machine

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
)

// Timings of Run's loops.
const (
	retryEffects = 30 * time.Second // after a purge that failed
	controlEvery = 30 * time.Second // syncing from the control plane
)

// Effects are what revocations do on this machine. The agent implements
// it over the runtime and the mesh.
type Effects interface {
	// Purge removes everything owner has on this machine: containers,
	// volumes, databases and open streams. It's retried while it fails.
	Purge(ctx context.Context, owner string) (node.Purged, error)
	// Disconnect closes every session of the device with TLS fingerprint
	// tlsFP, the runtime's and the mesh's.
	Disconnect(tlsFP string)
}

// ControlFunc returns a caller for the control plane the machine enrolled
// through, waiting briefly for its link.
type ControlFunc func(ctx context.Context) (control.Caller, error)

// Run acts on revocations as they reach the log and drops envelopes that
// are no longer current. If the machine enrolled through a control plane
// and ctl is set, it also keeps the log and the envelopes up to date from
// it, and [Machine.Secrets] fetches missing envelopes through ctl. Run
// blocks until ctx ends or the Machine is closed, and waits for its
// goroutines before it returns. Call it once.
func (m *Machine) Run(ctx context.Context, fx Effects, ctl ControlFunc) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(m.ctx, cancel)
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { m.watch(ctx, fx) })
	if _, ok := m.Control(); ok && ctl != nil {
		m.mu.Lock()
		m.ctl = ctl
		m.mu.Unlock()
		wg.Go(func() { m.follow(ctx, ctl) })
	}
}

// watch applies each record's effects once, in order, persisting how far
// it got so a restart picks up the rest.
func (m *Machine) watch(ctx context.Context, fx Effects) {
	for ctx.Err() == nil {
		changed := m.log.Changed()
		failed := m.act(ctx, fx)
		m.dropStale()
		var retry <-chan time.Time
		if failed {
			retry = time.After(retryEffects)
		}
		select {
		case <-changed:
		case <-retry:
		case <-ctx.Done():
		}
	}
}

// act does the effects of the records after the last acted on, then
// retries the purges that failed. It reports whether one still fails.
func (m *Machine) act(ctx context.Context, fx Effects) bool {
	m.mu.Lock()
	acted, team := m.tf.Acted, m.tf.Team
	m.mu.Unlock()
	if team == "" {
		return false
	}
	for _, r := range m.log.Since(acted, 0) {
		m.actOn(fx, r)
		m.mu.Lock()
		m.tf.Acted = r.Seq
		err := m.saveLocked()
		m.mu.Unlock()
		if err != nil {
			m.o.Log.Error("saving the team file", "err", err)
			return true
		}
	}
	return m.purge(ctx, fx)
}

// actOn does one record's effects. The log has it applied already, so
// TeamAuth and Authorize refuse whoever it revokes before this cuts off
// what they have open. A removed person's purge is queued (purge).
func (m *Machine) actOn(fx Effects, r trust.Record) {
	switch r.Kind {
	case trust.KindPersonRemove:
		var b trust.PersonRemoveBody
		if json.Unmarshal(r.Body, &b) != nil || len(b.ID) < tunnel.OwnerIDLen {
			return
		}
		for _, fp := range m.devicesOf(b.ID, "") {
			fx.Disconnect(fp)
		}
		m.mu.Lock()
		owner := b.ID[:tunnel.OwnerIDLen]
		if !slices.Contains(m.tf.Purge, owner) {
			m.tf.Purge = append(m.tf.Purge, owner)
		}
		m.mu.Unlock()
	case trust.KindDeviceRevoke:
		var b trust.DeviceRevokeBody
		if json.Unmarshal(r.Body, &b) != nil {
			return
		}
		for _, fp := range m.devicesOf("", b.ID) {
			fx.Disconnect(fp)
		}
		m.o.Log.Info("device revoked: disconnected", "device", b.ID)
	case trust.KindMachineRemove:
		m.checkRemoved()
	}
}

// purge purges each queued owner, dropping those done, and reports
// whether any is left.
func (m *Machine) purge(ctx context.Context, fx Effects) bool {
	m.mu.Lock()
	queue := slices.Clone(m.tf.Purge)
	m.mu.Unlock()
	if len(queue) == 0 {
		return false
	}
	var left []string
	for _, owner := range queue {
		got, err := fx.Purge(ctx, owner)
		if err != nil {
			m.o.Log.Error("purging a removed person", "owner", owner, "err", err, "retry_in", retryEffects)
			left = append(left, owner)
			continue
		}
		m.o.Log.Info("person removed: purged", "owner", owner, "containers", got.Containers, "volumes", got.Volumes,
			"databases", got.Databases, "streams", got.Streams)
	}
	m.mu.Lock()
	m.tf.Purge = left
	err := m.saveLocked()
	m.mu.Unlock()
	if err != nil {
		m.o.Log.Error("saving the team file", "err", err)
	}
	return len(left) > 0
}

// devicesOf lists the TLS fingerprints of a person's devices, or of one
// device, revoked ones included.
func (m *Machine) devicesOf(person, device string) []string {
	var out []string
	m.log.View(func(st *trust.State) {
		for _, d := range st.Devices() {
			if (person != "" && d.Person == person) || (device != "" && d.ID == device) {
				out = append(out, d.TLS)
			}
		}
	})
	return out
}

// checkRemoved warns, once, when this machine is no longer in its team.
func (m *Machine) checkRemoved() {
	in := true
	m.log.View(func(st *trust.State) { _, in = m.self(st) })
	m.mu.Lock()
	defer m.mu.Unlock()
	if in || m.removed {
		return
	}
	m.removed = true
	m.o.Log.Warn("this machine was removed from its team: it refuses every team credential now; " +
		"what runs here keeps running until stopped by hand")
}

// follow keeps the log and the envelopes up to date from the control
// plane: at once, then every controlEvery. Pushed records arrive between.
func (m *Machine) follow(ctx context.Context, ctl ControlFunc) {
	for ctx.Err() == nil {
		if c, err := ctl(ctx); err == nil {
			if err := m.syncFrom(ctx, c); err != nil {
				m.o.Log.Info("sync from the control plane", "err", err)
			}
			m.fetchMissing(ctx)
		}
		select {
		case <-time.After(controlEvery):
		case <-ctx.Done():
		}
	}
}
