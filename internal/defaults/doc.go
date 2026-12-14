// Package defaults holds a project's placement defaults: where each compose
// service runs when nobody has moved it.
//
// There are three parts. The committed file, .displacer.yaml at the
// project root ([File], [Load], [Write]), names a placement for each
// service, and can add whether it's shared with the team, how hard advice
// should push it off this machine, and which team environment it runs
// with. The per-user role mapping in .displacer/roles.json ([Roles])
// says which of this person's agents each role means. And [Infer]
// suggests placements from the compose file alone, for a project that
// has no file yet.
//
// The committed file names roles, never agents, because teammates pair
// different servers. local is this machine. remote is the project's
// default agent, as `up --remote` resolves it. Any other name is a role
// that each person maps to one of their own agents.
package defaults
