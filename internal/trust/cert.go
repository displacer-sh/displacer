package trust

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// certDomain separates certificate signatures from record signatures.
const certDomain = "displacer-trust-cert-v1"

// MaxCertLife bounds how far past now a certificate's NotAfter may be, so
// a control plane cannot hand out certificates that outlive revocation by
// much, whatever clocks say.
const MaxCertLife = 25 * time.Hour

// ErrBehind means a certificate was issued against records the verifier
// has not applied yet. Sync the log and verify again.
var ErrBehind = errors.New("trust: certificate is newer than this log; sync and retry")

// ErrCert wraps every other certificate refusal.
var ErrCert = errors.New("trust: certificate refused")

// Cert is a short-lived statement by a control key that a device or
// machine, connecting with the TLS fingerprint TLS, is current as of the
// log's seq Head. Make one with [IssueCert] and check it with
// [State.VerifyCert].
type Cert struct {
	// Team is the team's ID.
	Team string `json:"team"`
	// Subject is the device ID, or the machine name when Machine is set.
	Subject string `json:"subject"`
	// Machine says Subject names a machine rather than a device.
	Machine bool `json:"machine"`
	// TLS is the fingerprint of the TLS certificate the cert is good for.
	TLS string `json:"tls"`
	// Head is the log seq the issuer had applied. 0 means no records.
	Head uint64 `json:"head"`
	// NotAfter is when the cert expires.
	NotAfter time.Time `json:"notAfter"`
	// Signer is the [PublicKey.ID] of the control key that signed it.
	Signer string `json:"signer"`
	// Sig is the Ed25519 signature over the cert's other fields.
	Sig []byte `json:"sig"`
	// Ext holds extensions a later build may add, as a JSON object under
	// the same rules as a record body's fields: anything at its top level
	// must be understood, and what's in its "optional" object may be
	// skipped. The signature covers it when it's set. This build adds
	// none, and refuses a certificate with a must-understand one.
	Ext json.RawMessage `json:"ext,omitempty"`
}

// Subject is who a certificate speaks for, as the log says at the time it's
// checked. For a device, Person, Identity, Role and Device are set. For a
// machine, Machine is true and Name and Tags are set.
type Subject struct {
	Machine  bool
	Person   string
	Identity string
	Role     string
	Device   string
	// Name is the machine's name.
	Name string
	Tags []string
}

// IssueCert signs a certificate with the control key k. It checks only the
// arguments' form: the caller decides whether the subject should have one,
// and a verifier refuses it unless k is a current control key of the team.
func IssueCert(k Key, team, subject string, machine bool, tlsFP string, head uint64, notAfter time.Time) (Cert, error) {
	if !k.Valid() {
		return Cert{}, errors.New("trust: issue certificate: no key")
	}
	if team == "" || subject == "" {
		return Cert{}, errors.New("trust: issue certificate: team and subject are required")
	}
	if !ValidTLS(tlsFP) {
		return Cert{}, errors.New("trust: issue certificate: TLS fingerprint is not 64 lowercase hex digits")
	}
	c := Cert{
		Team:     team,
		Subject:  subject,
		Machine:  machine,
		TLS:      tlsFP,
		Head:     head,
		NotAfter: notAfter.UTC().Round(0),
		Signer:   k.ID(),
	}
	c.Sig = k.Sign(c.signingBytes())
	return c, nil
}

// signingBytes is what a certificate's signature covers. Only a
// certificate with extensions has a ninth field, so every certificate
// signed before Ext existed still verifies, and an older verifier that
// ignores Ext gets a bad signature rather than misreading the cert.
func (c Cert) signingBytes() []byte {
	var e encoder
	e.string(certDomain)
	e.string(c.Team)
	e.string(c.Subject)
	e.bool(c.Machine)
	e.string(c.TLS)
	e.uint64(c.Head)
	e.time(c.NotAfter)
	e.string(c.Signer)
	if len(c.Ext) > 0 {
		e.bytes(c.Ext)
	}
	return e.buf
}

// checkExt refuses extensions this build must understand and doesn't:
// any key of Ext but "optional". It also refuses an Ext that isn't
// compact JSON, which wouldn't survive being sent on.
func (c Cert) checkExt() error {
	if len(c.Ext) == 0 {
		return nil
	}
	if !canonicalBody(c.Ext) {
		return fmt.Errorf("%w: its extensions aren't compact JSON", ErrCert)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(c.Ext, &top); err != nil || top == nil {
		return fmt.Errorf("%w: its extensions aren't a JSON object", ErrCert)
	}
	if raw, ok := top[bodyOptional]; ok {
		var opt map[string]json.RawMessage
		if err := json.Unmarshal(raw, &opt); err != nil || opt == nil {
			return fmt.Errorf("%w: its optional extensions aren't an object", ErrCert)
		}
		delete(top, bodyOptional)
	}
	if len(top) > 0 {
		return fmt.Errorf("%w: it has extensions this build doesn't know (%s): %w",
			ErrCert, strings.Join(slices.Sorted(maps.Keys(top)), ", "), ErrUpdate)
	}
	return nil
}

// VerifyCert checks c for a peer that connected with TLS fingerprint
// tlsFP, and returns who it speaks for. It refuses a certificate for
// another team, one not signed by a current control key, one expired or
// with NotAfter more than MaxCertLife ahead, one for another TLS
// fingerprint, and one whose subject is unknown, revoked or removed, or
// whose TLS no longer matches.
//
// A certificate whose Head is past this log gets ErrBehind, so its holder
// may sync this log forward. Everything that can be checked without the
// missing records is checked first: its signature when its signer is a
// control key this log already knows, its life and its TLS fingerprint.
// Only a signer this log doesn't know yet, which a newer control key
// would be, goes unchecked until the log catches up.
func (s *State) VerifyCert(c Cert, tlsFP string, now time.Time) (Subject, error) {
	if !s.started || c.Team != s.team {
		return Subject{}, fmt.Errorf("%w: it is for team %q, not this one", ErrCert, c.Team)
	}
	behind := c.Head > s.seq
	key, ok := s.control[c.Signer]
	switch {
	case ok && !key.Verify(c.signingBytes(), c.Sig):
		return Subject{}, fmt.Errorf("%w: bad signature", ErrCert)
	case !ok && !behind:
		return Subject{}, fmt.Errorf("%w: signer %s is not a current control key", ErrCert, c.Signer)
	}
	if err := c.checkExt(); err != nil {
		return Subject{}, err
	}
	if !now.Before(c.NotAfter) {
		return Subject{}, fmt.Errorf("%w: expired at %s", ErrCert, c.NotAfter.Format(time.RFC3339))
	}
	if c.NotAfter.Sub(now) > MaxCertLife {
		return Subject{}, fmt.Errorf("%w: valid for longer than %s", ErrCert, MaxCertLife)
	}
	if tlsFP == "" || c.TLS != tlsFP {
		return Subject{}, fmt.Errorf("%w: it is for another TLS identity", ErrCert)
	}
	if behind {
		return Subject{}, fmt.Errorf("%w (certificate head %d, log head %d)", ErrBehind, c.Head, s.seq)
	}
	if c.Machine {
		return s.machineSubject(c)
	}
	return s.deviceSubject(c)
}

// machineSubject checks that c's machine is current with the same TLS
// certificate.
func (s *State) machineSubject(c Cert) (Subject, error) {
	m, ok := s.machines[c.Subject]
	if !ok {
		return Subject{}, fmt.Errorf("%w: no machine %s", ErrCert, c.Subject)
	}
	if m.TLS != c.TLS {
		return Subject{}, fmt.Errorf("%w: machine %s has another TLS identity", ErrCert, c.Subject)
	}
	return Subject{Machine: true, Name: m.Name, Tags: slices.Clone(m.Tags)}, nil
}

// deviceSubject checks that c's device is current with the same TLS
// certificate and that its person hasn't been removed.
func (s *State) deviceSubject(c Cert) (Subject, error) {
	d, ok := s.devices[c.Subject]
	if !ok || d.Revoked {
		return Subject{}, fmt.Errorf("%w: no current device %s", ErrCert, c.Subject)
	}
	if d.TLS != c.TLS {
		return Subject{}, fmt.Errorf("%w: device %s has another TLS identity", ErrCert, c.Subject)
	}
	p, ok := s.Person(d.Person)
	if !ok {
		return Subject{}, fmt.Errorf("%w: person %s was removed", ErrCert, d.Person)
	}
	return Subject{Person: p.ID, Identity: p.Identity, Role: p.Role, Device: d.ID}, nil
}
