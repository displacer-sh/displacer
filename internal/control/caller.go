package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"displacer.sh/displacer/internal/controlstore"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
)

// Errors handlers return. Over a tunnel the caller sees only their text.
var (
	// ErrNotAllowed is the refusal when the caller's place in the team
	// doesn't allow the method.
	ErrNotAllowed = errors.New("control: not allowed")
	// ErrNoTeam is the refusal for a team this control plane doesn't
	// serve.
	ErrNoTeam = errors.New("control: this control plane doesn't serve that team")
)

// Who is who a session's TLS certificate is in one team: a current
// device of a current person, a current machine, or nobody the team knows.
// [Server.InTeam] works it out and hands it to the method. Its zero value
// is nobody, with no fingerprint.
type Who struct {
	fp      string
	device  *trust.Device
	person  trust.Person
	machine *trust.Machine
	// web is set by PersonWho: person acts through something other than
	// a device, and device is nil.
	web bool
}

// identify finds fp among st's current devices (whose person is current)
// and machines.
func identify(st *trust.State, fp string) Who {
	c := Who{fp: fp}
	if !trust.ValidTLS(fp) {
		return c
	}
	if d, ok := st.DeviceByTLS(fp); ok {
		if p, ok := st.Person(d.Person); ok {
			c.device, c.person = &d, p
		}
		return c
	}
	if m, ok := st.MachineByTLS(fp); ok {
		c.machine = &m
	}
	return c
}

// Known reports whether the caller is a current device or machine.
func (c Who) Known() bool { return c.device != nil || c.machine != nil }

// Admin reports whether the caller is a device of an owner or admin.
func (c Who) Admin() bool {
	return c.device != nil && (c.person.Role == trust.RoleOwner || c.person.Role == trust.RoleAdmin)
}

// Actor names the caller in the audit log: a person's identity, a
// machine's name, or the start of an unknown certificate's fingerprint.
func (c Who) Actor() string {
	switch {
	case c.device != nil, c.web:
		return c.person.Identity
	case c.machine != nil:
		return "machine:" + c.machine.Name
	}
	return "tls:" + short(c.fp)
}

// Access is who may call a method in a team, as [Server.InTeam] checks it.
type Access int

// Who may call a method, from the most open to the least.
const (
	// AnyNode is a current device or machine.
	AnyNode Access = iota
	// Appender is a current device, or anyone while the team has none. A
	// new team has no device until its owner's first is enrolled, and
	// until then only the records' signatures decide, as for the team
	// record itself. The same holds for recovery once every device is
	// gone.
	Appender
	// AdminOnly is a current device of an owner or admin.
	AdminOnly
)

// allows reports whether a lets c call a method in the team st.
func (a Access) allows(st *trust.State, c Who) bool {
	switch a {
	case AnyNode:
		return c.Known()
	case Appender:
		return c.device != nil || !hasDevice(st)
	case AdminOnly:
		return c.Admin()
	}
	return false
}

// hasDevice reports whether st has a current device of a current person.
func hasDevice(st *trust.State) bool {
	for _, d := range st.Devices() {
		if _, ok := st.Person(d.Person); ok && !d.Revoked {
			return true
		}
	}
	return false
}

// InTeam runs fn with team id's lock held and the caller identified,
// and returns what fn returns. It refuses, logging and auditing the
// refusal, when the Server doesn't serve the team ([ErrNoTeam]) or need
// doesn't allow the caller ([ErrNotAllowed]); fn doesn't run then. Every
// method that reads or changes a team goes through it, an extension's
// included. method names the method in logs and audit entries.
//
// While fn runs, it holds the team's lock and no other team's, so
// methods on one team are serial. fn may read [Team.State], append with
// [Server.AppendLocked] on the same t, and call [Server.Refuse],
// [Server.Audit], [Server.Serves], the Store and its own state. It mustn't
// call InTeam or [Server.TLSInUse], for this team or another: that
// deadlocks or risks deadlock. Store writes inside fn are serial with
// the team's other methods, which is how an extension keeps its own
// tables in step with the log. Neither t nor its State may be kept after
// fn returns.
func (s *Server) InTeam(ctx context.Context, p *tunnel.Peer, method, id string, need Access,
	fn func(t *Team, c Who) (any, error)) (any, error) {
	t := s.teamFor(id)
	if t == nil {
		return nil, s.Refuse(ctx, p, method, "", "", ErrNoTeam)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := identify(t.state, p.Fingerprint)
	if !need.allows(t.state, c) {
		return nil, s.Refuse(ctx, p, method, id, c.Actor(), ErrNotAllowed)
	}
	return fn(t, c)
}

// Refuse logs a refusal of method and returns err, for the handler to
// return in turn. When teamID is set, it also audits the refusal in that
// team's log, as actor, or as the caller's fingerprint if actor is empty.
// Pass teamID only for a team this Server serves, and "" otherwise, so a
// stranger can't fill the audit log of a team ID it made up. err must
// hold no secret: it's logged, stored and returned to the caller. Refuse
// takes no lock, so it's safe inside [Server.InTeam].
func (s *Server) Refuse(ctx context.Context, p *tunnel.Peer, method, teamID, actor string, err error) error {
	s.o.Log.Warn("control refused", "method", method, "team", teamID, "tls", short(p.Fingerprint),
		"node", p.Name, "err", err)
	if teamID != "" {
		if actor == "" {
			actor = "tls:" + short(p.Fingerprint)
		}
		s.Audit(ctx, teamID, actor, "refused", map[string]string{"method": method, "reason": err.Error()})
	}
	return err
}

// Audit appends an entry to a team's audit log, timed by the Server's
// clock. detail is marshaled to JSON and must hold no secret. A failure
// is logged and doesn't fail the call, and the write goes ahead even if
// ctx is canceled, so an answered call is never left unaudited. Audit
// takes no lock, so it's safe inside [Server.InTeam].
func (s *Server) Audit(ctx context.Context, teamID, actor, action string, detail any) {
	var raw json.RawMessage
	if detail != nil {
		b, err := json.Marshal(detail)
		if err != nil {
			s.o.Log.Error("audit detail", "err", err)
			return
		}
		raw = b
	}
	e := controlstore.Entry{Team: teamID, Time: s.o.Now(), Actor: actor, Action: action, Detail: raw}
	if _, err := s.o.Store.Audit(context.WithoutCancel(ctx), e); err != nil {
		s.o.Log.Error("audit", "team", teamID, "action", action, "err", err)
	}
}

// short is the first 12 digits of a fingerprint, for logs.
func short(fp string) string {
	if len(fp) > 12 {
		return fp[:12]
	}
	return fp
}

// strictJSON decodes b into v: unknown fields and trailing data are errors.
func strictJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.More() {
		return fmt.Errorf("trailing data")
	}
	return nil
}
