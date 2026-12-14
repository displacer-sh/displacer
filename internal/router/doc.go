// Package router is the laptop's host router: one HTTP listener on loopback
// that serves every running instance's HTTP services by hostname,
// <service>.<project>.localhost for a base and
// <service>.<instance>.<project>.localhost for a worktree overlay.
//
// It's a reverse proxy whose transport connects to the service where it
// runs (through the node, like a host route) instead of to a host port, so
// a route follows the service when it moves. Keep-alive and WebSocket
// upgrades pass through httputil.ReverseProxy unchanged. A hostname it
// doesn't know gets a 404 page that lists the ones it does.
package router
