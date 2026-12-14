// Package controlstore is the control plane's storage: one SQLite file
// holding, for any number of teams, each team's signed record log, its
// sealed environments and its audit log.
//
// It stores records and envelopes as opaque bytes. Checking signatures and
// chains is the caller's job. The store only keeps each team's log
// gap-free and linked by the hashes the caller supplies, and keeps each
// environment's envelope versions increasing.
//
// The schema also has tables for invites and enrollment requests, which
// the open core doesn't use. A control plane extension keeps them through
// [Store.DB] and [Store.InTx], so it shares the file, its schema version
// and its transactions with the rest.
//
// # Concurrency and durability
//
// A Store is safe for concurrent use. The database runs in WAL mode, so
// readers don't block the writer. Write transactions take SQLite's write lock when they begin
// rather than at their first write, so two writers can't both read the
// head and then race to extend it, and a writer waits up to ten seconds
// for another's lock before failing.
//
// # Schema versions
//
// [Open] brings an older database's schema up to date, one migration at a
// time in a single transaction, and refuses a database whose schema is
// newer than this build knows. Times are stored as UTC Unix nanoseconds.
package controlstore
