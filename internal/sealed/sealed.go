package sealed

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"

	"filippo.io/age"
)

// Recipient is someone an envelope is sealed to.
type Recipient struct {
	// ID names the device or machine. IDs must be non-empty and unique
	// within one call to Seal.
	ID string
	// Box is the recipient's raw 32-byte X25519 public key.
	Box []byte
}

// Envelope is one version of an environment's sealed values. Env, Version
// and Recipients are readable by anyone who holds the envelope. Data is
// readable only by the recipients.
type Envelope struct {
	// Env is the environment's name.
	Env string `json:"env"`
	// Version numbers the environment's envelopes. New values or a new
	// set of recipients are sealed as a new version.
	Version uint64 `json:"version"`
	// Recipients holds the recipients' IDs, sorted.
	Recipients []string `json:"recipients"`
	// Data is the age ciphertext of the JSON payload.
	Data []byte `json:"data"`
}

// ErrNotRecipient is returned by Open when the key is not one the
// envelope was sealed to.
var ErrNotRecipient = errors.New("sealed: this key is not a recipient of the envelope")

// ErrMismatch is returned by Open when the envelope's env, version or
// recipients differ from those sealed inside it.
var ErrMismatch = errors.New("sealed: envelope fields do not match its sealed contents")

// payload is what is encrypted. Field order is fixed, and encoding/json
// sorts map keys, so the encoding is deterministic.
type payload struct {
	Env        string            `json:"env"`
	Version    uint64            `json:"version"`
	Recipients []string          `json:"recipients"`
	Values     map[string]string `json:"values"`
}

// Seal encrypts values once, with age, to every recipient. It refuses an
// empty env, value names that aren't environment variable names, values
// holding a NUL byte or invalid UTF-8, and a recipient list that's empty
// or has an empty, repeated or malformed entry. A nil values map seals as
// an empty one. The returned envelope lists the recipients' IDs sorted.
func Seal(env string, version uint64, values map[string]string, to []Recipient) (Envelope, error) {
	if err := checkEnv(env); err != nil {
		return Envelope{}, err
	}
	if err := checkValues(values); err != nil {
		return Envelope{}, err
	}
	ids, recips, err := recipients(to)
	if err != nil {
		return Envelope{}, err
	}
	if values == nil {
		values = map[string]string{}
	}
	plain, err := marshalPayload(payload{Env: env, Version: version, Recipients: ids, Values: values})
	if err != nil {
		return Envelope{}, err
	}
	defer clear(plain)

	var out bytes.Buffer
	w, err := age.Encrypt(&out, recips...)
	if err != nil {
		return Envelope{}, fmt.Errorf("sealed: encrypt: %w", err)
	}
	if _, err := w.Write(plain); err != nil {
		return Envelope{}, fmt.Errorf("sealed: encrypt: %w", err)
	}
	if err := w.Close(); err != nil {
		return Envelope{}, fmt.Errorf("sealed: encrypt: %w", err)
	}
	return Envelope{Env: env, Version: version, Recipients: ids, Data: out.Bytes()}, nil
}

// Open decrypts e with a raw 32-byte X25519 private key and returns its
// values, after checking that e's fields match what was sealed. It returns
// [ErrNotRecipient] if the key isn't one e was sealed to, and [ErrMismatch]
// if e's Env, Version or Recipients differ from the sealed copy. Open
// knows nothing of signed records: a caller must first check that e
// matches the current env.set record, by [Envelope.Hash], version and
// recipients.
func Open(e Envelope, myBox []byte) (map[string]string, error) {
	id, err := newIdentity(myBox)
	if err != nil {
		return nil, fmt.Errorf("sealed: %w", err)
	}
	r, err := age.Decrypt(bytes.NewReader(e.Data), id)
	if err != nil {
		var noMatch *age.NoIdentityMatchError
		if errors.As(err, &noMatch) {
			return nil, ErrNotRecipient
		}
		return nil, errors.New("sealed: envelope data is corrupt or was tampered with")
	}
	plain, err := readAll(r, len(e.Data))
	defer clear(plain)
	if err != nil {
		return nil, errors.New("sealed: envelope data is corrupt or was tampered with")
	}
	var p payload
	if err := unmarshalPayload(plain, &p); err != nil {
		return nil, err
	}
	if p.Env != e.Env || p.Version != e.Version || !slices.Equal(p.Recipients, e.Recipients) {
		return nil, ErrMismatch
	}
	if p.Values == nil {
		p.Values = map[string]string{}
	}
	return p.Values, nil
}

// Names returns the names of values, sorted. A UI may show an
// environment's names but never its values.
func Names(values map[string]string) []string {
	names := make([]string, 0, len(values))
	for k := range values {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

// readAll reads r into one buffer sized for the ciphertext, which is never
// smaller than the plaintext, so no partly filled copy is left behind by
// growth. It grows anyway, zeroing the old buffer, if that ever fails.
func readAll(r io.Reader, size int) ([]byte, error) {
	buf := make([]byte, 0, size+1)
	for {
		if len(buf) == cap(buf) {
			bigger := make([]byte, len(buf), 2*cap(buf))
			copy(bigger, buf)
			clear(buf)
			buf = bigger
		}
		n, err := r.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if err == io.EOF {
			return buf, nil
		}
		if err != nil {
			return buf, err
		}
	}
}
