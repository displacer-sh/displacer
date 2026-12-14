// Package compose loads a project's compose file and converts it into the
// subset of the compose model that displacer runs.
//
// Loading goes through compose-go, the loader Docker Compose itself uses,
// so interpolation, profiles, .env files and the long and short syntaxes
// all behave as they do under docker compose. [Load] reads the file with
// the process environment. [LoadEnv] reads it with only the variables it's
// given, for a team base whose secrets come from the team.
//
// The result is a [Project] of [Service] values that hold only what
// displacer acts on: image or build, command, environment, TCP ports,
// volumes, health check, dependencies and resource limits. Each service
// also carries its x-displacer extension. It says where the service runs
// (placement), which port the host router serves (http_port), whether
// it's a database each worktree gets its own copy of (database), and how
// it behaves when it moves, forks or sits idle (volumes, fork, sleep).
//
// A few things are worked out rather than read: one-shot jobs, from
// depends_on's service_completed_successfully condition; a service's HTTP
// port, from its published and exposed ports; and the volume sizes needed
// by an engine that provisions volumes up front.
//
// The package also reads a build's .dockerignore the way BuildKit does,
// for the build contexts displacer sends to a remote node.
package compose
