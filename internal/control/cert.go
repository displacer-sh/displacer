package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// cert serves ctl.cert to a current device or machine: a certificate
// for the caller, signed by the control plane's key and naming the
// team's head. It refuses when the team's log doesn't name this key as a
// control key, when the team is stuck, and when the caller's build is
// below the team's minimum.
func (s *Server) cert(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	in, err := Decode[wire.CtlCertParams](params)
	if err != nil {
		return nil, err
	}
	return s.InTeam(ctx, p, wire.MCtlCert, in.Team, AnyNode, func(t *Team, c Who) (any, error) {
		if !t.state.IsControlKey(s.o.Key.ID()) {
			return nil, s.Refuse(ctx, p, wire.MCtlCert, in.Team, c.Actor(),
				errors.New("control: this control plane's key is not a current control key of the team"))
		}
		if t.stuck != nil {
			return nil, s.Refuse(ctx, p, wire.MCtlCert, in.Team, c.Actor(), t.stuck)
		}
		subject, machine := "", c.machine != nil
		if machine {
			subject = c.machine.Name
		} else {
			subject = c.device.ID
		}
		if floor := t.state.MinBuild(); !trust.BuildAtLeast(in.Build, floor) {
			return nil, s.Refuse(ctx, p, wire.MCtlCert, in.Team, c.Actor(),
				fmt.Errorf("control: no certificate: %w", trust.BuildBelowError(nodeWord(machine, subject), in.Build, floor)))
		}
		head, _ := t.state.Head()
		return trust.IssueCert(s.o.Key, in.Team, subject, machine, c.fp, head, s.o.Now().Add(s.o.CertTTL))
	})
}

// nodeWord names a certificate's subject for a message.
func nodeWord(machine bool, subject string) string {
	if machine {
		return "machine " + subject
	}
	return "this device"
}
