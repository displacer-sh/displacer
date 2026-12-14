package control

import (
	"fmt"
	"log/slog"
	"time"

	"displacer.sh/displacer/internal/controlstore"
	"displacer.sh/displacer/internal/trust"
)

// Extension adds methods to a Server, by method name. Pass extensions in
// [Options.Extensions]. The Server's own methods are what a team of one
// needs (records, certificates and environments). A control plane that
// takes people and machines through invites and enrollment requests adds
// those methods, and the audit log's, with an Extension.
//
// [New] calls each Extension once, in order, after it has loaded every
// team and put its own methods in place, and before it returns. The
// Extension may keep s and may call [Server.Store], [Server.Now] and
// [Server.Log] right away, for instance to set up its own tables. It
// mustn't call s's handlers or start serving: s isn't in use yet. Every
// handler it returns must be non-nil, and New fails if a method name is
// already served, by the Server or by an earlier Extension.
//
// A handler that reads or changes a team goes through [Server.InTeam],
// as the Server's own do: that's where the caller is identified and
// checked, and where the team's lock is held. A handler for callers not
// yet in a team, such as an enrollment request, checks the team with
// [Server.Serves] and [Server.TLSInUse] instead, outside InTeam. Either
// way, refusals go through [Server.Refuse] so they're logged and audited.
type Extension func(s *Server) map[string]Handler

// addExtensions adds o.Extensions' methods to s.handlers.
func (s *Server) addExtensions() error {
	for _, ext := range s.o.Extensions {
		for m, h := range ext(s) {
			if _, ok := s.handlers[m]; ok {
				return fmt.Errorf("control: method %q is served twice", m)
			}
			s.handlers[m] = h
		}
	}
	return nil
}

// Store returns the database the Server keeps its teams in. An extension
// may keep its own tables there, through [controlstore.Store.DB] and
// [controlstore.Store.InTx], and may add audit entries directly. It mustn't
// write the records or envelopes tables: records go through
// [Server.AppendLocked], which keeps the store and each team's state in
// step. The Server owns the store's lifetime, so don't close it.
func (s *Server) Store() *controlstore.Store { return s.o.Store }

// Now returns the time on the Server's clock ([Options.Now]). Extensions
// use it for expiry and audit times so tests can fake one clock.
func (s *Server) Now() time.Time { return s.o.Now() }

// Log returns the Server's operator log.
func (s *Server) Log() *slog.Logger { return s.o.Log }

// Serves reports whether this Server serves team id. It takes only the
// Server's own lock, briefly, so it's safe anywhere, inside
// [Server.InTeam] included.
func (s *Server) Serves(id string) bool { return s.teamFor(id) != nil }

// TLSInUse reports whether fp can't be enrolled in team id again, as
// [trust.State.TLSInUse] decides: it was given to any device of the team,
// revoked ones included, or belongs to a current machine. It's false for
// a team this Server doesn't serve.
//
// TLSInUse takes the team's lock, so calling it inside [Server.InTeam]
// for the same team deadlocks. Call it before InTeam, or inside InTeam
// read [Team.State] instead.
func (s *Server) TLSInUse(id, fp string) bool {
	t := s.teamFor(id)
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state.TLSInUse(fp)
}

// State returns the team's state, to read inside [Server.InTeam] while
// the team's lock is held. Don't keep it past InTeam's fn, and don't
// change it: records reach it only through [Server.AppendLocked], once
// they're stored.
func (t *Team) State() *trust.State { return t.state }
