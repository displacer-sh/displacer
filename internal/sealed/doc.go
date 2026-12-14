// Package sealed encrypts an environment's secrets end to end.
//
// An environment is a named set of variables and secrets, such as dev or
// staging-sandbox. [Seal] encrypts its values once with age
// (filippo.io/age) to a list of recipients, each a device or machine named
// by ID and holding a raw 32-byte X25519 public key. The result is an
// [Envelope]. The control plane stores envelopes and can't read them. A
// recipient calls [Open] with its own raw private key to get the values
// back.
//
// The plaintext is a JSON object holding the env name, the version, the
// recipient IDs and the values. That lets Open check that the envelope's
// visible fields are the ones it was sealed with, and return [ErrMismatch]
// if they aren't. age's header MAC and payload AEAD protect the ciphertext
// itself, including its set of recipient stanzas.
//
// [Envelope.Hash] covers every field of an envelope. An admin signs that
// hash, with the version and recipients, in the team's env.set record, and
// a node opens only an envelope that matches the current signed record. So
// a control plane that adds its own key as a recipient or swaps in another
// envelope is caught.
//
// The files split by concern: sealed.go seals and opens, hash.go computes
// the signed hash, validate.go checks names, values and recipients, and
// keys.go turns raw X25519 keys into age recipients and identities.
//
// Nothing here logs, and no error carries a value. Values leave this
// package only through Open. [Names] gives a UI what it may show.
//
// Memory: Seal and Open zero the plaintext byte buffers they own once done.
// That's all Go allows. The caller's map, the strings Open returns, the
// copies encoding/json and age make internally, the bech32 string a private
// key passes through and anything the garbage collector moved are out of
// reach and can't be wiped.
package sealed
