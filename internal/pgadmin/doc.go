// Package pgadmin is displacer's Postgres administration. It makes
// databases for worktrees and for teammates on a shared server, and moves a
// person's databases between servers.
//
// Everything runs as psql, pg_dump or pg_restore inside the server's own
// container. That needs no driver, no credentials outside the container and
// no extra ports. The caller says how to run a command there with a
// [Server]'s Exec and Stream: the controller goes through the exec RPC on
// whichever node runs the server, and an agent uses its own engine.
//
// A worktree's database is a copy of its base's ([OverlayName]). Postgres
// can't copy a database that has open connections, and an app always has
// some, so copies come from a template refreshed by dump and restore
// ([Server.Snapshot]).
//
// A move is a pg_dump in one server's container, streamed in pg_dump's
// custom format ([Server.Dump]), and a pg_restore into a fresh database in
// the other's ([Server.Replace]). What the target held before is kept
// aside under [KeptName] unless it held no tables, since the copy being
// moved is the newer one, as when a volume comes back from offline.
package pgadmin
