package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"displacer.sh/displacer/internal/controlstore"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// Certificate lifetimes, and the bound on one push.
const (
	// DefaultCertTTL is how long a certificate lasts when Options.CertTTL
	// is 0. It's short so a revocation takes effect soon, even on a node
	// that never got the record.
	DefaultCertTTL = 15 * time.Minute
	// SoloCertTTL is the lifetime a team of one's daemon uses. Its control
	// plane is the laptop itself, so machines need certificates that keep
	// working while the laptop sleeps.
	SoloCertTTL = 24 * time.Hour
	// pushTimeout bounds one push of new records to one node.
	pushTimeout = 10 * time.Second
)

// PushFunc sends params to the connected node whose TLS fingerprint is
// tlsFP, calling method there. It fails if no such node is connected.
type PushFunc func(ctx context.Context, tlsFP, method string, params any) error

// Options configure a Server.
type Options struct {
	// Store holds every team's records, envelopes and audit log. It's
	// required, and the Server doesn't close it.
	Store *controlstore.Store
	// Key is the control plane's own trust key, and it's required. A
	// team's control.key record for it lets it issue certificates for
	// that team.
	Key trust.Key
	// Name is the control plane's name, as ctl.info reports it.
	Name string
	// CertTTL is how long certificates last: DefaultCertTTL if 0, at most
	// trust.MaxCertLife.
	CertTTL time.Duration
	// Now is the clock for certificates and audit entries: time.Now if nil.
	Now func() time.Time
	// Log is the operator's log: slog.Default if nil.
	Log *slog.Logger
	// Push reaches connected devices and machines; nil sends nothing.
	Push PushFunc
	// Extensions add methods beyond records, certificates and
	// environments. See [Extension].
	Extensions []Extension
}

// Handler serves one control method. p is the caller's session, whose
// Fingerprint is all that identifies the caller, and params is the raw
// JSON the caller sent, to decode with [Decode]. The result is marshaled
// to JSON for the caller. An error's text is what the caller sees, so it
// must hold no secret. Handlers run concurrently, one per call, with none
// of the Server's locks held.
type Handler func(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error)

// Server is a control plane serving any number of teams. Make one with
// [New] and stop it with [Server.Close]. It's safe for concurrent use.
type Server struct {
	o        Options
	handlers map[string]Handler

	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu    sync.Mutex
	teams map[string]*Team
}

// Team is one team's state, guarded by its own lock. Appends hold it from
// checking a record until it's stored and applied, so they're serial. A
// method sees a Team only inside [Server.InTeam], with the lock held, and
// mustn't keep it past that.
type Team struct {
	mu    sync.Mutex
	state *trust.State
	// stuck is set when the store holds a record this build can't read
	// (trust.ErrUpdate; a newer control plane stored it). The team is
	// served only records until the control plane is updated: no appends,
	// since the store has that seq already, and no certificates, since
	// the record may revoke someone.
	stuck error
}

// New loads every team's log from the store and returns a Server for them.
// A log that doesn't verify is an error: the store was changed behind the
// control plane's back. After loading, New adds the Server's own methods
// and then each of o.Extensions' in order (see [Extension]). ctx bounds
// loading only. The Server's pushes run until [Server.Close].
func New(ctx context.Context, o Options) (*Server, error) {
	if o.Store == nil || !o.Key.Valid() {
		return nil, errors.New("control: a store and a key are required")
	}
	if o.CertTTL == 0 {
		o.CertTTL = DefaultCertTTL
	}
	if o.CertTTL < 0 || o.CertTTL > trust.MaxCertLife {
		return nil, fmt.Errorf("control: certificate lifetime %s is not between 0 and %s", o.CertTTL, trust.MaxCertLife)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	sctx, stop := context.WithCancel(context.WithoutCancel(ctx))
	s := &Server{o: o, teams: map[string]*Team{}, ctx: sctx, stop: stop}
	if err := s.load(ctx); err != nil {
		stop()
		return nil, err
	}
	s.handlers = map[string]Handler{
		wire.MCtlInfo:   s.info,
		wire.MCtlSync:   s.sync,
		wire.MCtlAppend: s.appendRPC,
		wire.MCtlCert:   s.cert,
		wire.MCtlEnvGet: s.envGet,
		wire.MCtlEnvPut: s.envPut,
	}
	if err := s.addExtensions(); err != nil {
		stop()
		return nil, err
	}
	return s, nil
}

// load applies every stored record to a fresh State per team. A record
// this build can't read marks its team stuck rather than failing.
func (s *Server) load(ctx context.Context) error {
	ids, err := s.o.Store.Teams(ctx)
	if err != nil {
		return fmt.Errorf("control: list teams: %w", err)
	}
	for _, id := range ids {
		recs, err := s.o.Store.Records(ctx, id, 0, 0)
		if err != nil {
			return fmt.Errorf("control: team %s: %w", id, err)
		}
		t := &Team{state: trust.NewState()}
		for _, sr := range recs {
			var r trust.Record
			if err := json.Unmarshal(sr.Raw, &r); err != nil {
				return fmt.Errorf("control: team %s record %d: %w", id, sr.Seq, err)
			}
			err := t.state.Apply(r)
			if errors.Is(err, trust.ErrUpdate) {
				t.stuck = fmt.Errorf("control: team %s: %w", id, err)
				s.o.Log.Error("a team's log needs a newer displacer; serving its records only", "team", id, "err", err)
				break
			}
			if err != nil {
				return fmt.Errorf("control: team %s: %w", id, err)
			}
		}
		s.teams[id] = t
	}
	s.o.Log.Info("control plane loaded", "teams", len(ids), "key", s.o.Key.ID())
	return nil
}

// Close stops pushes in flight and waits for them. It doesn't close the
// store.
func (s *Server) Close() {
	s.stop()
	s.wg.Wait()
}

// KeyID returns the ID of the control plane's key.
func (s *Server) KeyID() string { return s.o.Key.ID() }

// RPCs returns the control methods for a mesh node, extensions' included,
// open to unknown TLS clients (mesh.KindClient). The mesh checks nothing
// more: each handler checks its caller itself, through [Server.InTeam].
func (s *Server) RPCs() map[string]mesh.RPC {
	out := make(map[string]mesh.RPC, len(s.handlers))
	for m, h := range s.handlers {
		out[m] = mesh.RPC{From: []string{mesh.KindClient}, Serve: h}
	}
	return out
}

// Local returns a Caller in this process that the Server knows by tlsFP
// and name. A team of one's daemon uses it to run the control plane with
// no listener. Its Call behaves like tunnel.Peer.Call: params and results
// pass through JSON as they would on the wire. A handler's error comes
// back as the Go value it returned, but over a tunnel the caller gets
// only its text, so code that must work both ways matches errors by text.
func (s *Server) Local(tlsFP, name string) Caller {
	return localCaller{s: s, peer: &tunnel.Peer{Name: name, Fingerprint: tlsFP}}
}

// localCaller is the Caller [Server.Local] returns.
type localCaller struct {
	s    *Server
	peer *tunnel.Peer
}

// Call runs method's handler as l.peer, through JSON both ways.
func (l localCaller) Call(ctx context.Context, method string, params, result any) error {
	h, ok := l.s.handlers[method]
	if !ok {
		return fmt.Errorf("control: unknown method %q", method)
	}
	in, err := json.Marshal(params)
	if err != nil {
		return err
	}
	res, err := h(ctx, l.peer, in)
	if err != nil {
		return err
	}
	if result == nil || res == nil {
		return nil
	}
	out, err := json.Marshal(res)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, result)
}

// teamFor returns a team's entry, or nil if this server doesn't serve it.
func (s *Server) teamFor(id string) *Team {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.teams[id]
}

// Decode decodes a method's params strictly: unknown fields and trailing
// data are errors. Every handler, an extension's included, decodes with
// it, because clients rely on a refused field to detect an older control
// plane (see [Client.Cert]).
func Decode[T any](params json.RawMessage) (T, error) {
	var v T
	if err := strictJSON(params, &v); err != nil {
		return v, fmt.Errorf("control: bad params: %w", err)
	}
	return v, nil
}
