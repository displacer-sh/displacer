package trust

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Errors [State.Apply] wraps, so callers can tell a refusal's cause with
// errors.Is. A record that needs a newer build wraps [ErrUpdate] instead.
var (
	// ErrChain means the record doesn't follow the log's head: another
	// team, a seq that isn't the next one, a prev that isn't the head's
	// hash, or a team record anywhere but first.
	ErrChain = errors.New("trust: record does not follow the log")
	// ErrSignature means the signature doesn't verify with the key the
	// record names.
	ErrSignature = errors.New("trust: bad signature")
	// ErrNotAllowed means the signer isn't a current key of the team, or
	// may not sign records of this kind or with this body.
	ErrNotAllowed = errors.New("trust: signer may not sign this")
	// ErrInvalid means the record is malformed or doesn't fit the state,
	// such as adding a device that already exists.
	ErrInvalid = errors.New("trust: invalid record")
)

// handler checks a record of one kind against the state and returns the
// change to make, which cannot fail. Nothing is changed until every check
// has passed.
type handler func(s *State, r Record, g signer) (commit func(), err error)

// handlers checks and applies each kind but the team record, which
// [State.Apply] handles itself.
var handlers = map[string]handler{
	KindAdminAdd:      applyAdminAdd,
	KindAdminRemove:   applyAdminRemove,
	KindControlKey:    applyControlKey,
	KindControlRemove: applyControlRemove,
	KindPersonAdd:     applyPersonAdd,
	KindPersonRole:    applyPersonRole,
	KindPersonRemove:  applyPersonRemove,
	KindDeviceAdd:     applyDeviceAdd,
	KindDeviceRevoke:  applyDeviceRevoke,
	KindMachineAdd:    applyMachineAdd,
	KindMachineTags:   applyMachineTags,
	KindMachineRemove: applyMachineRemove,
	KindPolicy:        applyPolicy,
	KindEnvSet:        applyEnvSet,
	KindEnvRemove:     applyEnvRemove,
	KindMinBuild:      applyMinBuild,
	KindTeamName:      applyTeamName,
	KindRepoSet:       applyRepoSet,
	KindRepoRemove:    applyRepoRemove,
}

// signer is who signed a record, as the state knows them. One key may be
// more than one of these: a person's device key may also be their admin
// key. device is set only when isDev is.
type signer struct {
	id     string
	key    PublicKey
	root   bool
	admin  bool
	isDev  bool
	device Device
}

// isDeviceOf reports whether the signer is a current device of person.
func (g signer) isDeviceOf(person string) bool { return g.isDev && g.device.Person == person }

// mayAdmin reports whether the signer may sign admin-only kinds. The root
// key may sign anything an admin may.
func (g signer) mayAdmin() bool { return g.root || g.admin }

// Apply checks r against the state and, only if every check passes,
// applies it. In order: the team matches; seq follows the head; prev is
// the head's hash; the signature is good; the signer may sign this kind;
// the body is valid and consistent with the state. A refused record
// leaves s as it was.
//
// The error wraps [ErrChain], [ErrSignature], [ErrNotAllowed] or
// [ErrInvalid] for a record that must never apply, and [ErrUpdate] for one
// a newer build might apply. To try a record without risking s, apply it
// to [State.Clone] first.
func (s *State) Apply(r Record) error {
	s.init()
	if err := s.checkChain(r); err != nil {
		return err
	}
	if r.Kind == KindTeam {
		return s.applyTeam(r)
	}
	g, err := s.signer(r)
	if err != nil {
		return err
	}
	h, ok := handlers[r.Kind]
	if !ok {
		return needsUpdate(r, "is a kind this build doesn't know")
	}
	commit, err := h(s, r, g)
	if err != nil {
		return err
	}
	commit()
	s.seq, s.hash = r.Seq, r.Hash()
	return nil
}

// init makes a zero State usable, as NewState would have.
func (s *State) init() {
	if s.people == nil {
		*s = *NewState()
	}
}

// checkChain checks team, seq, prev, and that the body will survive a
// round trip through JSON.
func (s *State) checkChain(r Record) error {
	if !s.started {
		if r.Seq != 1 || r.Kind != KindTeam {
			return fmt.Errorf("%w: record %d: an empty log starts with a team record at seq 1", ErrChain, r.Seq)
		}
		if r.Prev != "" {
			return fmt.Errorf("%w: record 1 names a previous record", ErrChain)
		}
		if r.Team == "" {
			return fmt.Errorf("%w: record 1 names no team", ErrInvalid)
		}
	} else {
		if r.Team != s.team {
			return fmt.Errorf("%w: record %d is for team %q, not %q", ErrChain, r.Seq, r.Team, s.team)
		}
		if r.Seq <= s.seq {
			return fmt.Errorf("%w: record %d is already in the log (head %d)", ErrChain, r.Seq, s.seq)
		}
		if r.Seq != s.seq+1 {
			return fmt.Errorf("%w: record %d skips ahead of head %d", ErrChain, r.Seq, s.seq)
		}
		if r.Prev != s.hash {
			return fmt.Errorf("%w: record %d does not follow the head's hash", ErrChain, r.Seq)
		}
		if r.Kind == KindTeam {
			return fmt.Errorf("%w: record %d: a team record may only be first", ErrChain, r.Seq)
		}
	}
	if !canonicalBody(r.Body) {
		return fmt.Errorf("%w: record %d: body is not compact canonical JSON", ErrInvalid, r.Seq)
	}
	if r.At.IsZero() {
		return fmt.Errorf("%w: record %d has no time", ErrInvalid, r.Seq)
	}
	return nil
}

// applyTeam applies the first record, which is signed by the root key it
// carries. The root key is read loosely first so the signature is checked
// before anything else in the body decides what happens: a forged team
// record from a later build gets ErrSignature, not ErrUpdate.
func (s *State) applyTeam(r Record) error {
	var b TeamBody
	if err := json.Unmarshal(r.Body, &b); err != nil {
		return fmt.Errorf("%w: record 1: team body: %w", ErrInvalid, err)
	}
	if err := b.Root.Validate(); err != nil {
		return fmt.Errorf("%w: record 1: root key: %w", ErrInvalid, err)
	}
	if err := r.Verify(b.Root); err != nil {
		return fmt.Errorf("%w: %w", ErrSignature, err)
	}
	b = TeamBody{}
	if err := DecodeBody(r, &b); err != nil {
		return err
	}
	if err := b.Validate(); err != nil {
		return fmt.Errorf("%w: record 1: %w", ErrInvalid, err)
	}
	s.team, s.name, s.founding, s.root = r.Team, b.Name, b.Name, b.Root.clone()
	s.started = true
	s.seq, s.hash = r.Seq, r.Hash()
	return nil
}

// signer finds r's signer among the root, admin and current device keys,
// and checks the signature.
func (s *State) signer(r Record) (signer, error) {
	g := signer{id: r.Signer}
	if r.Signer == s.root.ID() {
		g.root, g.key = true, s.root
	}
	if a, ok := s.admins[r.Signer]; ok {
		g.admin, g.key = true, a.Key
	}
	if d, ok := s.deviceByKey(r.Signer); ok {
		g.isDev, g.device, g.key = true, d, d.Key
	}
	if r.Signer == "" || g.key.ID() != r.Signer {
		return signer{}, fmt.Errorf("%w: record %d: signer %s is not a current key of the team", ErrNotAllowed, r.Seq, r.Signer)
	}
	if err := r.Verify(g.key); err != nil {
		return signer{}, fmt.Errorf("%w: %w", ErrSignature, err)
	}
	return g, nil
}

// notAllowed is the error for a signer without the right.
func notAllowed(r Record, who string) error {
	return fmt.Errorf("%w: record %d: %s must be signed by %s", ErrNotAllowed, r.Seq, r.Kind, who)
}

// invalid is the error for a body that is wrong or does not fit the state.
func invalid(r Record, format string, args ...any) error {
	return fmt.Errorf("%w: record %d: %s: %s", ErrInvalid, r.Seq, r.Kind, fmt.Sprintf(format, args...))
}

// decode decodes and validates r's body. The error wraps ErrUpdate when
// the body needs a newer build, and ErrInvalid otherwise.
func decode[B interface{ Validate() error }](r Record) (B, error) {
	var b B
	if err := DecodeBody(r, &b); err != nil {
		return b, err
	}
	if err := b.Validate(); err != nil {
		return b, invalid(r, "%v", err)
	}
	return b, nil
}
