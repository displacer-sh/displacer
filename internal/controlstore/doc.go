// Package controlstore is the control plane's storage: one database
// holding, for any number of teams, each team's signed record log, its
// sealed environments and its audit log. It's a SQLite file on laptops
// and for a team of one, and Postgres for the hosted control plane:
// [Open] picks by the address it's given.
//
// It stores records and envelopes as opaque bytes. Checking signatures and
// chains is the caller's job. The store only keeps each team's log
// gap-free and linked by the hashes the caller supplies, and keeps each
// environment's envelope versions increasing.
//
// The schema also has tables for invites and enrollment requests, which
// the open core doesn't use. A control plane extension keeps them through
// [Store.DB] and [Store.InTx], so it shares the database, its schema
// version and its transactions with the rest. It writes its SQL with ?
// placeholders and runs it through [Store.Rebind]; [Dialect] says what
// else differs.
//
// # Concurrency and durability
//
// A Store is safe for concurrent use. On SQLite the database runs in WAL
// mode, so readers don't block the writer. Write transactions take
// SQLite's write lock when they begin rather than at their first write,
// so two writers can't both read the head and then race to extend it, and
// a writer waits up to ten seconds for another's lock before failing. On
// Postgres write transactions are SERIALIZABLE and retried when they lose
// a race, which gives the same guarantee without a single writer.
//
// # Schema versions
//
// [Open] brings an older database's schema up to date, one migration at a
// time in a single transaction, and refuses a database whose schema is
// newer than this build knows. Each migration is written for both
// dialects. Times are stored as UTC Unix nanoseconds.
package controlstore
