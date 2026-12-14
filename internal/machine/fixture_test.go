package machine

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// discard is a logger that drops everything.
var discard = slog.New(slog.DiscardHandler)

func mustKey(t *testing.T) trust.Key {
	t.Helper()
	k, err := trust.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func mustID(t *testing.T) string {
	t.Helper()
	id, err := trust.NewID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustIdentity(t *testing.T) *tunnel.Identity {
	t.Helper()
	id, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// device is a person's laptop: its trust key and TLS identity.
type device struct {
	id     string
	person string
	key    trust.Key
	tls    *tunnel.Identity
}

// team is a team as its admin's device sees it: the keys and the log.
type team struct {
	t    *testing.T
	id   string
	st   *trust.State
	recs []trust.Record
	now  time.Time

	root, admin, ctl trust.Key
	// owner, member and viewer are person IDs, one of each role.
	owner, member, viewer     string
	ownerDev, memDev, viewDev device
}

// newTeam signs a team with an owner, a member and a viewer, each with a
// device, a control key and the default policy.
func newTeam(t *testing.T) *team {
	t.Helper()
	f := &team{t: t, id: mustID(t), st: trust.NewState(), now: time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC),
		root: mustKey(t), admin: mustKey(t), ctl: mustKey(t),
		owner: mustID(t), member: mustID(t), viewer: mustID(t)}
	f.add(f.root, trust.KindTeam, trust.TeamBody{Name: "Acme", Root: f.root.Public()})
	f.add(f.root, trust.KindAdminAdd, trust.AdminBody{Person: f.owner, Key: f.admin.Public()})
	f.add(f.admin, trust.KindControlKey, trust.ControlKeyBody{Key: f.ctl.Public()})
	f.add(f.root, trust.KindPersonAdd, trust.PersonAddBody{ID: f.owner, Name: "Olive", Identity: "olive@acme.dev", Role: trust.RoleOwner})
	f.add(f.admin, trust.KindPersonAdd, trust.PersonAddBody{ID: f.member, Name: "Mel", Identity: "mel@acme.dev", Role: trust.RoleMember})
	f.add(f.admin, trust.KindPersonAdd, trust.PersonAddBody{ID: f.viewer, Name: "Vic", Identity: "vic@acme.dev", Role: trust.RoleViewer})
	f.ownerDev = f.addDevice(f.owner, "olive-mbp")
	f.memDev = f.addDevice(f.member, "mel-mbp")
	f.viewDev = f.addDevice(f.viewer, "vic-mbp")
	f.add(f.admin, trust.KindPolicy, trust.PolicyBody{Document: defaultPolicy})
	return f
}

// defaultPolicy lets members run in dev anywhere, and in staging on
// machines tagged gpu.
const defaultPolicy = `grants:
  - who: [role:member]
    machines: ["*"]
    environments: [dev]
    can: [run, logs, exec, ports]
  - who: [role:member]
    machines: [tag:gpu]
    environments: [staging]
    can: [run]
`

// addDevice signs device.add for a new device of person.
func (f *team) addDevice(person, name string) device {
	d := device{id: mustID(f.t), person: person, key: mustKey(f.t), tls: mustIdentity(f.t)}
	f.add(f.admin, trust.KindDeviceAdd, trust.DeviceAddBody{ID: d.id, Person: person, Key: d.key.Public(),
		TLS: d.tls.Fingerprint, Name: name})
	return d
}

// sign signs the next record without adding it.
func (f *team) sign(k trust.Key, kind string, body any) trust.Record {
	f.t.Helper()
	_, head := f.st.Head()
	f.now = f.now.Add(time.Second)
	r, err := trust.Sign(k, f.id, f.st.Next(), head, kind, body, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

// add signs the next record and applies it.
func (f *team) add(k trust.Key, kind string, body any) trust.Record {
	f.t.Helper()
	r := f.sign(k, kind, body)
	if err := f.st.Apply(r); err != nil {
		f.t.Fatalf("apply %s: %v", kind, err)
	}
	f.recs = append(f.recs, r)
	return r
}

// addMachine signs machine.add for a machine's key and TLS fingerprint.
func (f *team) addMachine(name string, key trust.PublicKey, tls string, tags ...string) trust.Record {
	if tags == nil {
		tags = []string{}
	}
	return f.add(f.admin, trust.KindMachineAdd, trust.MachineAddBody{Name: name, Key: key, TLS: tls, Tags: tags})
}

// cert is a certificate for d, issued at the log's current head.
func (f *team) cert(d device, ttl time.Duration) trust.Cert {
	f.t.Helper()
	head, _ := f.st.Head()
	c, err := trust.IssueCert(f.ctl, f.id, d.id, false, d.tls.Fingerprint, head, time.Now().Add(ttl))
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

// effects is a fake runtime: what Purge and Disconnect were asked.
type effects struct {
	mu     sync.Mutex
	purged []string
	cut    []string
	fail   bool
}

func (e *effects) Purge(_ context.Context, owner string) (node.Purged, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.fail {
		return node.Purged{}, io.ErrUnexpectedEOF
	}
	e.purged = append(e.purged, owner)
	return node.Purged{Containers: 1}, nil
}

func (e *effects) Disconnect(fp string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cut = append(e.cut, fp)
}

// got is what Purge and Disconnect were asked so far.
func (e *effects) got() (purged, cut []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.purged...), append([]string(nil), e.cut...)
}

// echo is a runtime whose every service echoes.
func echo(_ *tunnel.Peer, h wire.Header, c net.Conn) {
	defer func() { _ = c.Close() }()
	tunnel.Reply(c, nil, nil)
	if h.Op == wire.OpDial {
		_, _ = io.Copy(c, c)
	}
}

// server is a machine on a mesh, listening on loopback.
type server struct {
	m    *Machine
	mesh *mesh.Mesh
	id   *tunnel.Identity
	addr string
	dir  string
}

// newServer opens a machine in dir ("" for a new one) and serves its mesh.
func newServer(t *testing.T, name, dir string, id *tunnel.Identity) *server {
	t.Helper()
	if dir == "" {
		dir = t.TempDir()
	}
	if id == nil {
		id = mustIdentity(t)
	}
	m, err := Open(Options{Dir: dir, Name: name, TLS: id.Fingerprint, Log: discard})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	ms := mesh.New(ctx, mesh.Config{Name: name, Identity: id, Role: mesh.RoleAgent, Token: m.JoinCode(),
		Handler: echo, RPCs: m.RPCs(), TeamAuth: m.TeamAuth, TokenAuth: m.TokenAuth,
		PeerCheck: m.PeerCheck, PeerCred: m.PeerCred, Loopback: true, Log: discard})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = ms.Listen(ctx, ln); close(done) }()
	t.Cleanup(func() { cancel(); ms.Close(); <-done; m.Close() })
	return &server{m: m, mesh: ms, id: id, addr: ln.Addr().String(), dir: dir}
}

// dial connects to s as a client with this TLS identity, presenting token
// and cred if set.
func (s *server) dial(t *testing.T, id *tunnel.Identity, name, token string, cred json.RawMessage) (*tunnel.Peer, error) {
	t.Helper()
	cc := tunnel.ClientConfig{Identity: id, Fingerprint: s.id.Fingerprint, Node: name, Token: token}
	if cred != nil {
		cc.Cred = func() json.RawMessage { return cred }
	}
	p, err := tunnel.DialTCP(t.Context(), s.addr, cc)
	if err == nil {
		t.Cleanup(func() { _ = p.Close() })
	}
	return p, err
}

// session connects d to s with cred, and answers ctl.sync from f's log on
// it, as a device does.
func (f *team) session(t *testing.T, s *server, d device, cred json.RawMessage) *tunnel.Peer {
	t.Helper()
	p, err := s.dial(t, d.tls, "dev-"+d.id[:6], "", cred)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	recs := append([]trust.Record(nil), f.recs...)
	go p.Serve(func(_ *tunnel.Peer, h wire.Header, c net.Conn) {
		defer func() { _ = c.Close() }()
		var in wire.CtlSyncParams
		if h.Method != wire.MCtlSync || json.Unmarshal(h.Params, &in) != nil {
			tunnel.Reply(c, nil, io.ErrUnexpectedEOF)
			return
		}
		var out []trust.Record
		for _, r := range recs {
			if r.Seq > in.After {
				out = append(out, r)
			}
		}
		tunnel.Reply(c, wire.CtlRecords{Team: f.id, Records: out}, nil)
	})
	return p
}
