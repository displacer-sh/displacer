package machine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
)

var (
	errNoTeam   = errors.New("this machine isn't in a team yet")
	errRemoved  = errors.New("this machine was removed from its team")
	errCodeUsed = errors.New("this machine's join code was used: it admits only its team")
	errCodeOld  = errors.New("this machine's join credential expired: make a new one with `displacer machine new`")
)

// maxSyncCerts bounds the certificates kept for sessions admitted to sync.
const maxSyncCerts = 256

// MachineCred is what a machine presents to another machine of its team
// as its link credential (mesh.LinkSpec.Cred). The other checks it against
// the log by the TLS certificate it connected with. Its JSON is
// {"machine":"<name>"}.
type MachineCred struct {
	// Machine is the presenting machine's name in the team's log.
	Machine string `json:"machine"`
}

// TeamAuth is mesh.Config.TeamAuth: it decides what a session that
// presented cred from node, over a TLS certificate with fingerprint fp,
// may do. A [MachineCred] is admitted as [mesh.KindPeer] if the log gives
// that name to fp. A device's certificate is admitted as
// [mesh.KindController], owned by the first [tunnel.OwnerIDLen] characters
// of its person's ID, or as [mesh.KindSync] when it was issued at a log
// head this machine hasn't reached yet. Everything else is refused. So is
// everything while this machine is in no team or has been removed from
// it, and everything but sync while its build is below the team's
// minimum.
func (m *Machine) TeamAuth(cred json.RawMessage, node, fp string) (tunnel.Auth, error) {
	if m.Team() == "" {
		return tunnel.Auth{}, errNoTeam
	}
	if mc, ok := machineCred(cred); ok {
		return m.machineAuth(mc, fp)
	}
	var c trust.Cert
	if err := json.Unmarshal(cred, &c); err != nil {
		return tunnel.Auth{}, errors.New("credential is not a team certificate")
	}
	var (
		auth tunnel.Auth
		err  error
	)
	m.log.View(func(st *trust.State) {
		if _, ok := m.self(st); !ok {
			err = errRemoved
			return
		}
		sub, verr := st.VerifyCert(c, fp, m.o.Now())
		switch {
		case errors.Is(verr, trust.ErrBehind):
			auth.Kind = mesh.KindSync
		case verr != nil:
			err = verr
		case m.belowMinBuild(st) != nil:
			err = m.belowMinBuild(st)
		case sub.Machine:
			auth.Kind = mesh.KindPeer
		default:
			auth = tunnel.Auth{Kind: mesh.KindController, Owner: sub.Person[:tunnel.OwnerIDLen]}
		}
	})
	if err != nil {
		m.o.Log.Info("refused a team credential", "node", node, "tls", short(fp), "err", err)
		return tunnel.Auth{}, err
	}
	if auth.Kind == mesh.KindSync {
		m.keepSyncCert(fp, c)
	}
	return auth, nil
}

// machineCred decodes a MachineCred, which only a machine sends.
func machineCred(cred json.RawMessage) (MachineCred, bool) {
	var mc MachineCred
	d := json.NewDecoder(bytes.NewReader(cred))
	d.DisallowUnknownFields()
	if err := d.Decode(&mc); err != nil || mc.Machine == "" {
		return MachineCred{}, false
	}
	return mc, true
}

// machineAuth admits another current machine of the team, by the name
// the log gives its TLS certificate.
func (m *Machine) machineAuth(mc MachineCred, fp string) (tunnel.Auth, error) {
	if err := m.peerOK(fp); err != nil {
		return tunnel.Auth{}, err
	}
	var name string
	m.log.View(func(st *trust.State) {
		if pm, ok := st.MachineByTLS(fp); ok {
			name = pm.Name
		}
	})
	if name != mc.Machine {
		return tunnel.Auth{}, fmt.Errorf("machine %q isn't in the team with this certificate", mc.Machine)
	}
	return tunnel.Auth{Kind: mesh.KindPeer}, nil
}

// PeerCheck is mesh.Config.PeerCheck: an introduced peer must be another
// current machine of this team, by its TLS certificate.
func (m *Machine) PeerCheck(_, fp string) error { return m.peerOK(fp) }

// peerOK refuses fp unless it's another current machine of this team. It
// refuses everyone while this machine is out of the team or below the
// team's minimum build.
func (m *Machine) peerOK(fp string) error {
	if m.Team() == "" {
		return errNoTeam
	}
	var err error
	m.log.View(func(st *trust.State) {
		if _, ok := m.self(st); !ok {
			err = errRemoved
			return
		}
		if _, ok := st.MachineByTLS(fp); !ok || fp == m.o.TLS {
			err = errors.New("that certificate isn't a machine of this team")
			return
		}
		err = m.belowMinBuild(st)
	})
	return err
}

// belowMinBuild is the refusal while this machine's build is below the
// team's minimum, or nil. Sessions that only bring records (KindSync)
// stay open, so a lowered minimum still reaches it.
func (m *Machine) belowMinBuild(st *trust.State) error {
	if floor := st.MinBuild(); !trust.BuildAtLeast(m.o.Build, floor) {
		return trust.BuildBelowError("machine "+m.o.Name, m.o.Build, floor)
	}
	return nil
}

// MinBuild is the oldest displacer release the team accepts, or "" for
// none or while this machine is in no team. The agent never updates
// itself below it.
func (m *Machine) MinBuild() string {
	var floor string
	m.log.View(func(st *trust.State) { floor = st.MinBuild() })
	return floor
}

// PeerCred is mesh.Config.PeerCred: this machine's [MachineCred], or nil
// while the log doesn't list it as a current machine.
func (m *Machine) PeerCred() json.RawMessage {
	var name string
	m.log.View(func(st *trust.State) {
		if me, ok := m.self(st); ok {
			name = me.Name
		}
	})
	if name == "" {
		return nil
	}
	b, _ := json.Marshal(MachineCred{Machine: name})
	return b
}

// TokenAuth is mesh.Config.TokenAuth: a session that proved the join
// code may only enroll this machine ([mesh.KindEnroll]). It's admitted
// only while the code is unused and, for a join credential, not expired.
func (m *Machine) TokenAuth(node, fp string) (tunnel.Auth, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.code == "" || m.tf.Team != "" {
		m.o.Log.Info("refused a token session", "node", node, "tls", short(fp))
		return tunnel.Auth{}, errCodeUsed
	}
	if m.prov != nil && m.prov.Expired(m.o.Now()) {
		m.o.Log.Info("refused a token session: the join credential expired", "node", node, "tls", short(fp), "expired", m.prov.Expires)
		return tunnel.Auth{}, errCodeOld
	}
	return tunnel.Auth{Kind: mesh.KindEnroll}, nil
}

// keepSyncCert remembers the certificate a KindSync session showed, to
// tell when the log has caught up with it.
func (m *Machine) keepSyncCert(fp string, c trust.Cert) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.syncCerts) >= maxSyncCerts {
		clear(m.syncCerts)
	}
	m.syncCerts[fp] = c
}

// short is enough of a fingerprint for a log line.
func short(fp string) string {
	if len(fp) > 12 {
		return fp[:12]
	}
	return fp
}
