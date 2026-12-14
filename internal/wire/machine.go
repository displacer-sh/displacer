package wire

import "displacer.sh/displacer/internal/trust"

// Methods a machine (displacer agent) answers for its team's devices and
// the control plane. A device is a person's laptop and a machine is a
// server; both belong to a team through its signed records.
const (
	// MCtlEnvPush: devices and the control plane push an environment's
	// envelope to a machine, CtlEnvelope -> nothing. The machine keeps it
	// only if it matches the team's current env.set record.
	MCtlEnvPush = "ctl.env.push"
	// MEnrollOffer: a session that proved a machine's one-time join code,
	// nothing -> EnrollOffer. The machine's trust key and name, so a device
	// can show the six words and sign machine.add.
	MEnrollOffer = "enroll.offer"
)

// EnrollOffer is what a machine that isn't in a team yet offers to join one.
type EnrollOffer struct {
	Name  string          `json:"name"`
	Key   trust.PublicKey `json:"key"`
	TLS   string          `json:"tls"`   // its TLS certificate's fingerprint
	Words []string        `json:"words"` // trust.Words(Key)
}
