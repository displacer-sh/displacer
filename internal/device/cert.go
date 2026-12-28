package device

import (
	"context"
	"encoding/json"
	"time"

	"displacer.sh/displacer/internal/trust"
)

// renewCheck is how often the device looks at its certificate's age.
const renewCheck = 30 * time.Second

// RenewCert gets a fresh certificate from the control plane and keeps it.
// It catches up with the control plane's log first, so this device's copy
// knows the key that signs the certificate. If the team changes while it
// waits, it returns [ErrNoTeam] and keeps nothing.
func (d *Device) RenewCert(ctx context.Context) (trust.Cert, error) {
	l, err := d.teamLog()
	if err != nil {
		return trust.Cert{}, err
	}
	c, err := d.caller(ctx)
	if err != nil {
		return trust.Cert{}, err
	}
	if err := catchUp(ctx, c, l); err != nil {
		return trust.Cert{}, err
	}
	cert, err := c.Cert(ctx, l.Team(), d.o.Build)
	if err != nil {
		return trust.Cert{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.log != l {
		return trust.Cert{}, ErrNoTeam
	}
	// Round(0) drops the monotonic clock, which stops while a laptop sleeps
	// and would put the renewal off past the certificate's end.
	d.cert, d.certAt = cert, d.o.Now().Round(0)
	return cert, nil
}

// Cert returns the current certificate, and false if there is none. It
// may have expired.
func (d *Device) Cert() (trust.Cert, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cert, d.cert.Sig != nil
}

// Cred returns what this device shows a machine it connects to
// (mesh.LinkSpec.Cred): its current certificate as JSON, or nil when it
// has none that is still valid.
func (d *Device) Cred() json.RawMessage {
	cert, ok := d.Cert()
	if !ok || !d.o.Now().Before(cert.NotAfter) {
		return nil
	}
	b, err := json.Marshal(cert)
	if err != nil {
		return nil
	}
	return b
}

// CertRefused asks for a new certificate soon. The daemon calls it when a
// machine refused this one, perhaps because the control key changed or it
// was issued before a record the machine has.
func (d *Device) CertRefused() { d.renewSoon() }

// renewSoon wakes renewLoop to renew now. It never blocks: a wake already
// waiting covers this one.
func (d *Device) renewSoon() {
	select {
	case d.renewNow <- struct{}{}:
	default:
	}
}

// renewDue reports whether the certificate is past half its life, by the
// wall clock: that's what machines judge it by.
func (d *Device) renewDue(now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.log == nil {
		return false
	}
	if d.cert.Sig == nil {
		return true
	}
	half := d.cert.NotAfter.Sub(d.certAt) / 2
	return !now.Before(d.certAt.Add(half))
}

// renewLoop renews the certificate at half its life, when asked to, and
// when the team changes. It runs until the device closes.
func (d *Device) renewLoop() {
	for {
		force := false
		select {
		case <-d.ctx.Done():
			return
		case <-time.After(renewCheck):
		case <-d.renewNow:
			force = true
		case <-d.changed():
		}
		if !force && !d.renewDue(d.o.Now()) {
			continue
		}
		if !d.InTeam() {
			continue
		}
		ctx, cancel := context.WithTimeout(d.ctx, 30*time.Second)
		cert, err := d.RenewCert(ctx)
		cancel()
		if err != nil {
			d.o.Log.Info("renew certificate", "err", err)
			continue
		}
		d.o.Log.Debug("certificate renewed", "until", cert.NotAfter)
	}
}
