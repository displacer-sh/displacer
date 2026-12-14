// Package mcp exposes a running displacer project to coding agents over the
// Model Context Protocol, on the stdio transport.
//
// It's a thin client of the displacer daemon, so an agent sees exactly what
// the CLI and the app see. [Serve] runs one session. It registers the tools
// (status, shift, fork, sync, logs and the rest in tools.go, and the intent
// tools need, done, advice and apply in intent.go), lists the session with
// the daemon as a coding agent, and reports each tool call so the app can
// show it. Every call resolves the project from the directory the server
// was started in, so the server may start before the project does.
//
// [Brief] is the short summary a SessionStart hook prints into an agent's
// context. It's drawn from the same status the tools report.
package mcp
