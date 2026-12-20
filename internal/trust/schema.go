package trust

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// bodySchema and bodyOptional are the two reserved keys of a record body.
// They let builds of different ages share one signed log.
//
// A record's signature covers its body's exact bytes, so a reader can check
// a record it only partly understands and then decide whether it may apply
// it. The rules:
//
//   - "schema" is the body's schema version for its kind, a whole number
//     from 1. Missing means 1. A reader that knows only an older schema for
//     the kind stops at the record.
//   - "optional" is an object of additions a reader may skip. A reader
//     takes what it knows from it and ignores the rest.
//   - Any other field the reader doesn't know is must-understand: the
//     reader stops at the record.
//   - A record kind the reader doesn't know is must-understand too.
//
// Stopping means the reader keeps the state it had and applies nothing from
// that record on. Nothing after it could apply anyway: each record names the
// hash of the one before. The reader reports [ErrUpdate] with the record's
// seq until displacer is updated. [State.Apply] checks the chain and
// signature before any of this, so a forged record can't make a reader stop.
//
// Records written before these keys existed have neither, and read as
// schema 1. Writers leave both keys out unless they need them, so older
// builds can still read the log. To change a kind's body, add the field
// under "optional" if an older reader may safely ignore it. Otherwise raise
// the kind's entry in schemas, write the new schema number in the body, and
// expect older readers to stop there.
const (
	bodySchema   = "schema"
	bodyOptional = "optional"
)

// schemas is the newest body schema this build understands, by kind.
var schemas = map[string]int{
	KindTeam:          1,
	KindAdminAdd:      1,
	KindAdminRemove:   1,
	KindControlKey:    1,
	KindControlRemove: 1,
	KindPersonAdd:     1,
	KindPersonRole:    1,
	KindPersonRemove:  1,
	KindDeviceAdd:     1,
	KindDeviceRevoke:  1,
	KindMachineAdd:    1,
	KindMachineTags:   1,
	KindMachineRemove: 1,
	KindPolicy:        1,
	KindEnvSet:        1,
	KindEnvRemove:     1,
	KindMinBuild:      1,
	KindTeamName:      1,
	KindRepoSet:       1,
	KindRepoRemove:    1,
}

// ErrUpdate means a signed record or certificate holds something this
// build doesn't understand and mustn't guess at. A log stops at such a
// record and keeps refusing until displacer is updated.
var ErrUpdate = errors.New("update displacer to read this team's log")

// UpdateError says which record needs a newer build, and why. It matches
// [ErrUpdate] with errors.Is.
type UpdateError struct {
	// Seq is the record's position in the log.
	Seq uint64
	// Kind is the record's kind, which may be one this build doesn't know.
	Kind string
	// Why says what this build doesn't understand, for people to read.
	Why string
}

// Error names the record and says that displacer needs updating.
func (e *UpdateError) Error() string {
	return fmt.Sprintf("trust: record %d (%s) %s: %s", e.Seq, e.Kind, e.Why, ErrUpdate)
}

// Is makes errors.Is(err, ErrUpdate) true.
func (e *UpdateError) Is(target error) bool { return target == ErrUpdate }

// needsUpdate is the [UpdateError] for r, with a reason.
func needsUpdate(r Record, format string, args ...any) error {
	return &UpdateError{Seq: r.Seq, Kind: r.Kind, Why: fmt.Sprintf(format, args...)}
}

// DecodeBody decodes r's body into v by the rules on bodySchema: the
// reserved keys are checked and taken out, then the rest must match v
// exactly. An error wraps [ErrUpdate] when the body needs a newer build and
// [ErrInvalid] when it's malformed. A field v doesn't have counts as one a
// newer build added, but only if the body would otherwise decode, so a body
// with a field of the wrong type is invalid rather than new. The signature
// isn't checked here: callers check it first.
func DecodeBody(r Record, v any) error {
	known, ok := schemas[r.Kind]
	if !ok {
		return needsUpdate(r, "is a kind this build doesn't know")
	}
	rest, err := splitBody(r, known)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(rest))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		if json.Unmarshal(rest, v) == nil {
			return needsUpdate(r, "has fields this build doesn't know (%v)", err)
		}
		return fmt.Errorf("%w: record %d: %s body: %w", ErrInvalid, r.Seq, r.Kind, err)
	}
	return nil
}

// splitBody checks the body's reserved keys against the newest schema
// this build knows for its kind and returns the body without them.
func splitBody(r Record, known int) ([]byte, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(r.Body, &top); err != nil || top == nil {
		return nil, fmt.Errorf("%w: record %d: %s body is not a JSON object", ErrInvalid, r.Seq, r.Kind)
	}
	_, hasSchema := top[bodySchema]
	_, hasOptional := top[bodyOptional]
	if !hasSchema && !hasOptional {
		return r.Body, nil
	}
	if raw, ok := top[bodySchema]; ok {
		var v int
		if err := json.Unmarshal(raw, &v); err != nil || v < 1 {
			return nil, fmt.Errorf("%w: record %d: %s body: schema is not a whole number from 1", ErrInvalid, r.Seq, r.Kind)
		}
		if v > known {
			return nil, needsUpdate(r, "has schema %d and this build reads up to %d", v, known)
		}
		delete(top, bodySchema)
	}
	if raw, ok := top[bodyOptional]; ok {
		var opt map[string]json.RawMessage
		if err := json.Unmarshal(raw, &opt); err != nil || opt == nil {
			return nil, fmt.Errorf("%w: record %d: %s body: optional is not an object", ErrInvalid, r.Seq, r.Kind)
		}
		delete(top, bodyOptional)
	}
	return json.Marshal(top)
}

// DecodeOptional decodes the "optional" object of r's body into v, taking
// the fields v has and skipping the rest, as an older reader would skip
// them all. A body without one leaves v as it is. A malformed one is an
// error; callers that may ignore it do.
func DecodeOptional(r Record, v any) error {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(r.Body, &top); err != nil {
		return fmt.Errorf("%w: record %d: %s body is not a JSON object", ErrInvalid, r.Seq, r.Kind)
	}
	raw, ok := top[bodyOptional]
	if !ok {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%w: record %d: %s body: optional: %w", ErrInvalid, r.Seq, r.Kind, err)
	}
	return nil
}
