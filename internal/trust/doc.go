// Package trust holds a team's keys, its signed record log, the state the
// log describes, and the short-lived certificates a control plane issues.
// It decides who may do what in a team. It does no I/O beyond reading and
// writing its own files, and it never talks to the network.
//
// # Keys
//
// Every actor holds a [Key]: an Ed25519 pair for signing and an X25519 pair
// for receiving sealed data. A key is named by its [PublicKey.ID]. Keys have
// one job each in a team:
//
//   - The root key signs the team record that starts the log. It may sign
//     anything an admin key may, and it's the only key that may add or
//     remove admin keys or add, change or remove an owner.
//   - Admin keys belong to people and sign the team's other changes.
//   - Device keys belong to a person's laptops. A device may enroll and
//     revoke other devices of the same person. A person's device key may
//     also be their admin key.
//   - Machine keys belong to enrolled servers.
//   - Control keys belong to control planes. They sign certificates and
//     nothing else, and can't receive an environment's secrets.
//
// A key that has been retired (a revoked device's, a removed machine's or a
// removed control key) never comes back, and neither does a revoked
// device's or a removed machine's TLS identity.
//
// # The log
//
// A team's history is a hash chain of [Record] values. Each names the hash
// of the one before it and is signed by a key the state at that point
// allows to sign its kind. [State.Apply] checks a record (chain, signature,
// signer's right, body) and applies it only if every check passes, so a
// [State] is always the result of a log that verifies. [LoadLog] and
// [AppendLog] keep the log on disk as JSON lines.
//
// A record's signature covers its body's exact bytes, which are never
// re-encoded. That lets a reader check a record it only partly understands,
// and [DecodeBody] decides whether it understands enough to apply it. When
// it doesn't, the log stops at that record with [ErrUpdate], and the state
// before it is kept.
//
// # Certificates
//
// A control key signs a [Cert] saying that a device or machine, connecting
// with a given TLS certificate, is current as of a log position. Certs last
// at most [MaxCertLife], so a revocation takes effect soon even where a peer
// can't see the log right away. [State.VerifyCert] checks one against the
// log and returns the [Subject] it speaks for.
//
// # Comparing keys by eye
//
// [Words] turns a public key into six words that two people read to each
// other to check they see the same key, for example when a machine joins.
package trust
