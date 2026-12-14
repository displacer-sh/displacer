package machine

import (
	"context"
	"errors"
	"fmt"

	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
)

// errNoPolicy refuses everything while the team's policy is missing or
// doesn't parse.
var errNoPolicy = errors.New("the team's policy is missing or doesn't parse: nothing is allowed until an admin sets one")

// Authorize is node.Options.Authorize: the person behind the device p
// connected as, by the log, may do op here only if the team's policy
// grants it on this machine (its name and current tags) in op.Env.
// Operations the node marks [node.AdminOnly] are allowed to the team's
// owners and admins only, whatever the policy says. A missing policy, or
// one that doesn't parse, refuses everything.
func (m *Machine) Authorize(_ context.Context, p *tunnel.Peer, op node.Op) error {
	if m.Team() == "" {
		return errNoTeam
	}
	var err error
	m.log.View(func(st *trust.State) { err = m.authorize(st, p.Fingerprint, op) })
	return err
}

// authorize is Authorize against st, for the device with TLS fingerprint
// fp. The session's owner must be that device's person, so a session
// can't act for someone else.
func (m *Machine) authorize(st *trust.State, fp string, op node.Op) error {
	me, ok := m.self(st)
	if !ok {
		return errRemoved
	}
	d, ok := st.DeviceByTLS(fp)
	if !ok {
		return errors.New("this device isn't in the team")
	}
	person, ok := st.Person(d.Person)
	if !ok {
		return errors.New("this device's person isn't in the team")
	}
	if op.Owner != person.ID[:tunnel.OwnerIDLen] {
		return errors.New("this session's owner isn't the device's person")
	}
	pol, err := m.policy(st.Policy())
	if err != nil {
		return err
	}
	if op.Capability == node.AdminOnly {
		if person.Role != policy.Owner && person.Role != policy.Admin {
			return fmt.Errorf("%s: only the team's owners and admins may ask this of %s", op.Action, me.Name)
		}
		return nil
	}
	s := policy.Subject{Person: person.ID, Identity: person.Identity, Role: person.Role}
	t := policy.Target{Machine: me.Name, Tags: me.Tags, Env: op.Env}
	if !pol.Allows(s, t, op.Capability) {
		return fmt.Errorf("%s: %s", op.Action, pol.Explain(s, t, op.Capability))
	}
	return nil
}

// policy parses the team's policy document, once per document. A missing
// or broken one is errNoPolicy, logged once.
func (m *Machine) policy(doc []byte) (policy.Policy, error) {
	m.polMu.Lock()
	defer m.polMu.Unlock()
	if m.polSeen && m.polDoc == string(doc) {
		return m.pol, m.polErr
	}
	m.polSeen, m.polDoc, m.pol, m.polErr = true, string(doc), policy.Policy{}, nil
	if len(doc) == 0 {
		m.polErr = errNoPolicy
		m.o.Log.Warn("the team has no policy; refusing everything")
		return m.pol, m.polErr
	}
	p, err := policy.Parse(doc)
	if err != nil {
		m.polErr = errNoPolicy
		m.o.Log.Warn("the team's policy doesn't parse; refusing everything", "err", err)
		return m.pol, m.polErr
	}
	m.pol = p
	return m.pol, nil
}
