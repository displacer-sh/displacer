package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"

	"displacer.sh/displacer/internal/srcsync"
	"displacer.sh/displacer/internal/wire"
)

// A service that bind-mounts the project's source (compose.Volume.Sync)
// runs on the laptop with the bind mount, and anywhere else with a synced
// copy of it: a volume on that node that srcsync keeps in step with the
// checkout. Before the service starts there, and before each run in it,
// the copy gets every change saved so far; after a run, what the run
// changed that git would see comes back to the checkout.

// sources is the instance's copies, by sourceKey.
type sources struct {
	mu      sync.Mutex
	reps    map[string]*srcsync.Replica
	remotes map[string]*sourceRemote // each replica's, by the same key
}

// SourceVolume is the volume on a node that holds the copy of service
// svc's mount i, for instance id.
func SourceVolume(id, svc string, i int) string {
	return fmt.Sprintf("dx_%s_%s_src%d", id, svc, i)
}

// sourceSpec makes spec, for svc on node n other than the laptop, mount
// copies of its source where the compose file bind-mounts it.
func (c *Controller) sourceSpec(spec *wire.ServiceSpec, svc string) {
	s := c.proj.Services[svc]
	for _, i := range s.Sources() {
		if i >= len(spec.Binds) {
			continue
		}
		v := s.Volumes[i]
		name := SourceVolume(c.id, svc, i)
		b := name + ":" + v.Target + ":"
		if v.RO {
			b += "ro,"
		}
		spec.Binds[i] = b + "nocopy"
		spec.Sources = append(spec.Sources, name)
	}
}

// replica is the copy of svc's mount i on node n, made on first use.
func (c *Controller) replica(svc string, i int, n string) (*srcsync.Replica, error) {
	rn, ok := c.nodeFor(n).(*RemoteNode)
	if !ok {
		return nil, fmt.Errorf("node %s can't keep a copy of %s's source", n, svc)
	}
	key := fmt.Sprintf("%s/%d@%s", svc, i, n)
	c.srcs.mu.Lock()
	defer c.srcs.mu.Unlock()
	if r := c.srcs.reps[key]; r != nil {
		return r, nil
	}
	if c.srcs.reps == nil {
		c.srcs.reps = map[string]*srcsync.Replica{}
	}
	remote := &sourceRemote{node: rn, project: c.id, volume: SourceVolume(c.id, svc, i)}
	state := filepath.Join(c.dir(), "sources", fmt.Sprintf("%s-%d-%s.json", svc, i, n))
	r := srcsync.New(c.proj.Services[svc].Volumes[i].Source, remote, state)
	c.srcs.reps[key] = r
	if c.srcs.remotes == nil {
		c.srcs.remotes = map[string]*sourceRemote{}
	}
	c.srcs.remotes[key] = remote
	return r, nil
}

// remoteSource reports whether svc runs on another node with a copy of
// its source, and which node.
func (c *Controller) remoteSource(svc string) (string, bool) {
	s := c.proj.Services[svc]
	if s == nil || len(s.Sources()) == 0 {
		return "", false
	}
	n := c.placementOf(svc)
	return n, n != "" && n != c.localName()
}

// syncSources sends the checkout's changes to every copy of svc's source
// on node n, and returns once n has them all.
func (c *Controller) syncSources(ctx context.Context, svc, n string) error {
	for _, i := range c.proj.Services[svc].Sources() {
		r, err := c.replica(svc, i, n)
		if err != nil {
			return err
		}
		res, err := r.Sync(ctx)
		if err != nil {
			return fmt.Errorf("syncing %s's source to %s: %w", svc, n, err)
		}
		if res.Sent+res.Deleted > 0 {
			c.log.Info("synced source", "service", svc, "node", n, "sent", res.Sent, "deleted", res.Deleted,
				"bytes", res.Bytes, "took", res.Took)
		}
	}
	return nil
}

// returnSources brings back what a run changed in svc's copies on n,
// saying on w what came back.
func (c *Controller) returnSources(ctx context.Context, svc, n string, w io.Writer) error {
	for _, i := range c.proj.Services[svc].Sources() {
		r, err := c.replica(svc, i, n)
		if err != nil {
			return err
		}
		back, err := r.Return(ctx)
		if err != nil {
			return fmt.Errorf("bringing back %s's changes from %s: %w", svc, n, err)
		}
		dir := c.proj.Services[svc].Volumes[i].Source
		sayReturned(w, n, c.relToProject(dir), back)
	}
	return nil
}

// relToProject is dir relative to the project, for messages.
func (c *Controller) relToProject(dir string) string {
	rel, err := filepath.Rel(c.proj.Dir, dir)
	if err != nil {
		return dir
	}
	return rel
}

// sayReturned says what came back from node n into dir.
func sayReturned(w io.Writer, n, dir string, back srcsync.Returned) {
	if back.Empty() {
		return
	}
	in := func(paths []string) string {
		out := make([]string, len(paths))
		for i, p := range paths {
			out[i] = filepath.ToSlash(filepath.Join(dir, p))
		}
		return strings.Join(out, ", ")
	}
	if len(back.Written) > 0 {
		_, _ = fmt.Fprintf(w, "displacer: brought back from %s: %s\n", n, in(back.Written))
	}
	if len(back.Deleted) > 0 {
		_, _ = fmt.Fprintf(w, "displacer: removed, as the run on %s did: %s\n", n, in(back.Deleted))
	}
	if len(back.Beside) > 0 {
		_, _ = fmt.Fprintf(w, "displacer: you changed these during the run, so the run's copies are beside them as *%s: %s\n",
			srcsync.ReturnSuffix, in(back.Beside))
	}
}

// sourceState is how svc's copies on n stand, for status: "" when n is
// the laptop or svc has no source to copy. It takes no controller lock.
func (c *Controller) sourceState(svc, n string) string {
	if s := c.proj.Services[svc]; s == nil || len(s.Sources()) == 0 || n == "" || n == c.localName() {
		return ""
	}
	c.srcs.mu.Lock()
	defer c.srcs.mu.Unlock()
	state := "source synced to " + n
	for _, i := range c.proj.Services[svc].Sources() {
		r := c.srcs.reps[fmt.Sprintf("%s/%d@%s", svc, i, n)]
		if r == nil {
			return "source not synced to " + n + " yet"
		}
		if st := r.Status(); st.Error != "" {
			return "source sync to " + n + " failed: " + st.Error
		}
	}
	return state
}

// sourceRemote is a copy on an agent, over OpSource.
type sourceRemote struct {
	node            *RemoteNode
	project, volume string
}

func (s *sourceRemote) peer() (peerStreams, error) {
	p, err := s.node.get()
	if err != nil {
		return nil, err
	}
	if err := s.node.need(p, wire.FeatSyncedSource); err != nil {
		return nil, err
	}
	return p, nil
}

// peerStreams is what sourceRemote needs of a tunnel.Peer.
type peerStreams interface {
	Send(ctx context.Context, op string, params any, body io.Reader, result any) error
	Receive(ctx context.Context, op string, params any, w io.Writer, result any) error
}

func (s *sourceRemote) params(action string) wire.SourceParams {
	return wire.SourceParams{Project: s.project, Volume: s.volume, Action: action}
}

// Put writes archive into the copy, then removes del.
func (s *sourceRemote) Put(ctx context.Context, archive io.Reader, del []string) (wire.SourceWritten, error) {
	var out wire.SourceWritten
	p, err := s.peer()
	if err != nil {
		return out, err
	}
	sp := s.params(wire.SourcePut)
	sp.Delete = del
	err = p.Send(ctx, wire.OpSource, sp, wire.Frame(archive), &out)
	return out, err
}

// List is every file in the copy.
func (s *sourceRemote) List(ctx context.Context, skip []string) ([]wire.SourceEntry, error) {
	p, err := s.peer()
	if err != nil {
		return nil, err
	}
	sp := s.params(wire.SourceList)
	sp.Skip = skip
	var buf bytes.Buffer
	if err := p.Receive(ctx, wire.OpSource, sp, &buf, nil); err != nil {
		return nil, err
	}
	var out []wire.SourceEntry
	dec := json.NewDecoder(&buf)
	for dec.More() {
		var e wire.SourceEntry
		if err := dec.Decode(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// Get writes a tar archive of paths in the copy to w.
func (s *sourceRemote) Get(ctx context.Context, paths []string, w io.Writer) error {
	p, err := s.peer()
	if err != nil {
		return err
	}
	sp := s.params(wire.SourceGet)
	sp.Paths = paths
	return p.Receive(ctx, wire.OpSource, sp, w, nil)
}
