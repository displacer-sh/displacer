package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/wire"
)

// recNode is a node that records what it is asked to do. Methods a move
// doesn't use come from the nil embedded Node and would panic.
type recNode struct {
	Node
	mu      sync.Mutex // reconcile starts services together
	name    string
	log     *callLog
	engine  string
	volumes map[string]wire.VolumeState // what Volumes reports
	failOn  string                      // a call name that fails
	failFor int                         // if set, failOn fails only this many times
	noVols  bool                        // answers like an agent from before volumes moved
	gone    bool                        // unreachable: every call is ErrNotConnected
	noWarm  bool                        // answers like an agent from before warming
	has     map[string]bool             // images it has, for WarmImage and HasImage
	expects []wire.VolumeTransfer       // every ExpectVolume, as given
	sized   bool                        // its volumes keep their size (Kubernetes)
	ver     *NodeVersion                // its build; nil is this build (versions_test.go)
	ran     []wire.ServiceSpec          // every RunService, as given
	made    map[string]bool             // "<service>/<role>" it has made, which Status reports
}

// Caps answers as a Docker node.
func (n *recNode) Caps(context.Context) (wire.Caps, error) {
	c := wire.DockerCaps
	c.SizedVolumes = n.sized
	return c, nil
}

type callLog struct {
	mu    sync.Mutex
	calls []string
}

func (l *callLog) add(s string) {
	l.mu.Lock()
	l.calls = append(l.calls, s)
	l.mu.Unlock()
}

func (n *recNode) do(call string) error {
	if n.gone {
		return ErrNotConnected
	}
	n.log.add(n.name + ":" + call)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.failOn != "" && strings.HasPrefix(call, n.failOn) {
		if n.failFor > 0 {
			n.failFor--
			if n.failFor == 0 {
				n.failOn = ""
			}
		}
		return errors.New(call + " failed")
	}
	return nil
}

func (n *recNode) Name() string { return n.name }
func (n *recNode) RunService(_ context.Context, s wire.ServiceSpec) error {
	n.mu.Lock()
	n.ran = append(n.ran, s)
	n.mu.Unlock()
	return n.mark(s.Service+"/service", true, n.do("run "+s.Service))
}
func (n *recNode) WaitService(context.Context, wire.Ref) error {
	return nil // every service is ready at once: not interesting
}
func (n *recNode) RemoveService(_ context.Context, r wire.Ref) error {
	return n.mark(r.Service+"/service", false, n.do("stop "+r.Service))
}
func (n *recNode) RunProxy(_ context.Context, p wire.ProxySpec) error {
	return n.mark(p.Service+"/proxy", true, n.do(fmt.Sprintf("proxy %s->%s hold=%v", p.Service, p.Target, p.Hold)))
}
func (n *recNode) RemoveProxy(_ context.Context, r wire.Ref) error {
	return n.mark(r.Service+"/proxy", false, nil) // start clears its slot's proxy every time: not logged
}
func (n *recNode) Teardown(context.Context, string) error {
	n.mu.Lock()
	n.made = nil
	n.mu.Unlock()
	return n.do("teardown")
}

// mark records that the container "<service>/<role>" now exists or is
// gone, unless err says the call failed, and returns err.
func (n *recNode) mark(key string, exists bool, err error) error {
	if err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.made == nil {
		n.made = map[string]bool{}
	}
	if exists {
		n.made[key] = true
	} else {
		delete(n.made, key)
	}
	return nil
}
func (n *recNode) EnsureImage(_ context.Context, image string) error {
	return n.do("image " + image)
}
func (n *recNode) WarmImage(_ context.Context, image string) (wire.ImageWarmed, error) {
	if n.noWarm {
		return wire.ImageWarmed{}, ErrUnsupported
	}
	return wire.ImageWarmed{Pulled: !n.has[image]}, n.do("warm " + image)
}
func (n *recNode) HasImage(_ context.Context, image string) (bool, error) { return n.has[image], nil }
func (n *recNode) Build(_ context.Context, p wire.BuildParams, tarCtx io.Reader) error {
	_, _ = io.Copy(io.Discard, tarCtx)
	return n.do("build " + p.Tag)
}
func (n *recNode) Volumes(_ context.Context, p wire.VolumesParams) (wire.VolumesInfo, error) {
	if n.noVols {
		return wire.VolumesInfo{}, ErrUnsupported
	}
	out := wire.VolumesInfo{Engine: n.engine}
	for _, v := range p.Volumes {
		st := n.volumes[v]
		st.Name = v
		out.Volumes = append(out.Volumes, st)
	}
	return out, nil
}
func (n *recNode) ExpectVolume(_ context.Context, t wire.VolumeTransfer, _ node.Progress) error {
	n.expects = append(n.expects, t)
	return n.do("expect " + t.Volume + " from " + t.Peer)
}
func (n *recNode) SendVolume(ctx context.Context, t wire.VolumeTransfer, _ node.Progress) (wire.VolumeCopied, error) {
	if err := ctx.Err(); err != nil { // a real copy stops when its context ends
		return wire.VolumeCopied{}, err
	}
	if err := n.do("send " + t.Volume + " to " + t.Peer); err != nil {
		return wire.VolumeCopied{}, err
	}
	return wire.VolumeCopied{Bytes: 1000}, nil
}
func (n *recNode) RemoveVolume(_ context.Context, p wire.VolumeParams) error {
	if err := n.do("rmvol " + p.Volume); err != nil {
		return err
	}
	delete(n.volumes, p.Volume)
	return nil
}
func (n *recNode) Status(context.Context, string) ([]wire.ContainerState, error) {
	if err := n.do("status"); err != nil {
		return nil, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []wire.ContainerState
	for _, key := range sortedKeys(n.made) {
		svc, role, _ := strings.Cut(key, "/")
		out = append(out, wire.ContainerState{Service: svc, Role: role, State: "running"})
	}
	return out, nil
}
func (n *recNode) RenameVolume(_ context.Context, p wire.VolumeRename) error {
	if err := n.do("rename " + p.Volume + " " + p.To); err != nil {
		return err
	}
	n.volumes[p.To] = n.volumes[p.Volume]
	delete(n.volumes, p.Volume)
	return nil
}

type recNodes struct{ m map[string]*recNode }

func (f recNodes) Local() Node          { return f.m["laptop"] }
func (f recNodes) Get(name string) Node { return f.m[name] }
func (f recNodes) Ensure(_ context.Context, name string) error {
	if f.m[name].gone {
		return ErrNotConnected
	}
	return nil
}
func (f recNodes) Info(name string) NodeStatus {
	return NodeStatus{Name: name, Connected: !f.m[name].gone}
}
func (f recNodes) Known(name string) bool { return f.m[name] != nil }

// moveSetup is a base with api and db (volume dbdata) up on the laptop, and
// box unused.
func moveSetup(t *testing.T) (*Controller, *callLog, map[string]*recNode) {
	t.Helper()
	log := &callLog{}
	full := map[string]wire.VolumeState{"dx_demo_dbdata": {Exists: true, Size: 5000}}
	nodes := map[string]*recNode{
		"laptop": {name: "laptop", log: log, engine: "e1", volumes: full},
		"box":    {name: "box", log: log, engine: "e2", volumes: map[string]wire.VolumeState{}},
	}
	p := testProject("api", "db")
	p.Dir = t.TempDir()
	p.Services["db"].Image = "postgres:17"
	p.Services["db"].Volumes = []compose.Volume{{Source: "dbdata", Target: "/var/lib/postgresql/data"}}
	c := New(Deps{Project: p, Nodes: recNodes{nodes}})
	c.leftoverWait = 50 * time.Millisecond
	c.placement = map[string]string{"db": "laptop", "api": "laptop"}
	c.running = map[string]bool{"laptop/db": true, "laptop/api": true}
	c.used = map[string]bool{"laptop": true}
	nodes["laptop"].made = map[string]bool{"db/service": true, "api/service": true}
	return c, log, nodes
}

func TestPlace_VolumeMove_StopsCopiesStartsThenRemovesSource(t *testing.T) {
	t.Parallel()
	c, log, _ := moveSetup(t)
	res, err := c.Place(context.Background(), "db", "box")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"box:warm postgres:17",                  // before the pause
		"box:proxy api->laptop hold=false",      // the target's names
		"laptop:stop db",                        // pause starts
		"laptop:proxy db->box hold=true",        // the slot it leaves
		"box:expect dx_demo_dbdata from laptop", // ticket first
		"laptop:send dx_demo_dbdata to box",     // then the source sends
		"box:status",                            // nothing was removed by hand
		"laptop:status",
		"box:run db",                      // pause ends when ready
		"box:status",                      // the ports it's reached on
		"laptop:proxy db->box hold=false", // release
		"laptop:rmvol dx_demo_dbdata",     // the move stands
	}
	if !reflect.DeepEqual(log.calls, want) {
		t.Errorf("calls:\n got %q\nwant %q", log.calls, want)
	}
	if c.placementOf("db") != "box" || res.Copied != 1000 || res.Paused == "" {
		t.Errorf("placement %s, result %+v", c.placementOf("db"), res)
	}
	if c.gate("db").Holding() {
		t.Error("still holding db")
	}
}

// TestPlace_VolumeMove_ProxiesHoldBeforeTheSourceStops moves db while api
// runs on edge, whose proxy for db points at the laptop. It holds before
// db stops there, or callers reach the old copy as it shuts down.
func TestPlace_VolumeMove_ProxiesHoldBeforeTheSourceStops(t *testing.T) {
	t.Parallel()
	c, log, nodes := moveSetup(t)
	nodes["edge"] = &recNode{name: "edge", log: log, engine: "e3", volumes: map[string]wire.VolumeState{}}
	if _, err := c.Place(context.Background(), "api", "edge"); err != nil {
		t.Fatal(err)
	}
	log.calls = nil
	if _, err := c.Place(context.Background(), "db", "box"); err != nil {
		t.Fatal(err)
	}
	held, stopped := slices.Index(log.calls, "edge:proxy db->laptop hold=true"), slices.Index(log.calls, "laptop:stop db")
	if held < 0 || stopped < 0 || held > stopped {
		t.Errorf("edge's proxy for db didn't hold before db stopped on the laptop:\n%q", log.calls)
	}
	if !slices.Contains(log.calls, "edge:proxy db->box hold=false") {
		t.Errorf("edge's proxy wasn't released to box:\n%q", log.calls)
	}
}

// TestPlace_VolumeMove_RecentConnectionFinishesBeforeTheStop: a host
// route's connection let through just before the move, still in its
// handshake, finishes before the old copy stops.
func TestPlace_VolumeMove_RecentConnectionFinishesBeforeTheStop(t *testing.T) {
	t.Parallel()
	c, log, _ := moveSetup(t)
	done := c.gate("db").Pass(context.Background())
	moved := make(chan error, 1)
	go func() {
		_, err := c.Place(context.Background(), "db", "box")
		moved <- err
	}()
	time.Sleep(150 * time.Millisecond)
	log.mu.Lock()
	early := slices.Contains(log.calls, "laptop:stop db")
	log.mu.Unlock()
	if early {
		t.Error("db stopped while a connection opened just before the move was still open")
	}
	done()
	if err := <-moved; err != nil {
		t.Fatal(err)
	}
	if c.gate("db").Holding() {
		t.Error("still holding db")
	}
}

// TestPlace_CallerGoneMidMove_MoveStillFinishes is the app's request
// timing out during a copy: the move must not stop with it.
func TestPlace_CallerGoneMidMove_MoveStillFinishes(t *testing.T) {
	t.Parallel()
	c, _, _ := moveSetup(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Place(ctx, "db", "box"); err != nil {
		t.Fatal(err)
	}
	if c.placementOf("db") != "box" {
		t.Errorf("db on %s, want box", c.placementOf("db"))
	}
}

func TestCopyVolumes_Sizes_GoWithTheTicket(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		size     int64 // x-displacer.size
		measured int64 // on the source; -1 unknown
		want     wire.VolumeTransfer
	}{
		{"measured, no size named", 0, 5000, wire.VolumeTransfer{Data: 5000}},
		{"size named", 20 << 30, 5000, wire.VolumeTransfer{Size: 20 << 30, Data: 5000}},
		{"unmeasured", 0, -1, wire.VolumeTransfer{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, nodes := moveSetup(t)
			c.proj.Services["db"].Volumes[0].Size = tt.size
			nodes["laptop"].volumes["dx_demo_dbdata"] = wire.VolumeState{Exists: true, Size: tt.measured}
			if _, err := c.Place(context.Background(), "db", "box"); err != nil {
				t.Fatal(err)
			}
			got := nodes["box"].expects
			if len(got) != 1 || got[0].Size != tt.want.Size || got[0].Data != tt.want.Data {
				t.Errorf("expects = %+v, want size %d data %d", got, tt.want.Size, tt.want.Data)
			}
		})
	}
}

func TestSpecFor_VolumeSize_NamedVolumesOnly(t *testing.T) {
	t.Parallel()
	p := testProject("db")
	p.Services["db"].Volumes = []compose.Volume{
		{Source: "dbdata", Target: "/data", Size: 20 << 30},
		{Source: "cache", Target: "/cache"},
		{Source: "/srv", Target: "/srv", Bind: true, Size: 1},
	}
	got := SpecFor(p, "demo", "db").VolumeRequests
	if want := map[string]int64{"dx_demo_dbdata": 20 << 30}; !maps.Equal(got, want) {
		t.Errorf("VolumeRequests = %v, want %v", got, want)
	}
}

func TestSpecFor_NoCopy_BindOptions(t *testing.T) {
	t.Parallel()
	p := testProject("db")
	p.Services["db"].Volumes = []compose.Volume{
		{Source: "state", Target: "/state", NoCopy: true},
		{Source: "conf", Target: "/conf", RO: true, NoCopy: true},
		{Source: "cache", Target: "/cache"},
		{Source: "/srv", Target: "/srv", Bind: true, NoCopy: true}, // a bind mount has no copy to skip
	}
	got := SpecFor(p, "demo", "db").Binds
	want := []string{"dx_demo_state:/state:nocopy", "dx_demo_conf:/conf:ro,nocopy", "dx_demo_cache:/cache", "/srv:/srv"}
	if !slices.Equal(got, want) {
		t.Errorf("Binds = %q, want %q", got, want)
	}
}

func TestPlace_VolumeMoveCopyFails_GoesBackWithSourceData(t *testing.T) {
	t.Parallel()
	c, log, nodes := moveSetup(t)
	nodes["laptop"].failOn = "send"
	if _, err := c.Place(context.Background(), "db", "box"); err == nil {
		t.Fatal("want an error")
	}
	got := strings.Join(log.calls, "\n")
	for _, w := range []string{"box:stop db", "box:rmvol dx_demo_dbdata", "laptop:run db", "box:teardown"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
	if strings.Contains(got, "laptop:rmvol") {
		t.Errorf("removed the source volume:\n%s", got)
	}
	if c.placementOf("db") != "laptop" || c.gate("db").Holding() {
		t.Errorf("placement %s, holding %v", c.placementOf("db"), c.gate("db").Holding())
	}
}

// TestPlace_LeftoverStuck_NextMoveClearsItNotRefuses is a partial copy
// the undo couldn't remove at all: it's remembered as displacer's own, so
// moving there again removes it and goes ahead instead of taking it for
// someone's data.
func TestPlace_LeftoverStuck_NextMoveClearsItNotRefuses(t *testing.T) {
	t.Parallel()
	c, log, nodes := moveSetup(t)
	nodes["laptop"].failOn, nodes["laptop"].failFor = "send", 1
	nodes["box"].failOn = "rmvol" // held for longer than the undo waits
	if _, err := c.Place(context.Background(), "db", "box"); err == nil {
		t.Fatal("want the first move to fail")
	}
	if got := c.leftovers["box"]; len(got) != 1 || got[0] != "dx_demo_dbdata" {
		t.Fatalf("leftovers = %v, want box's partial dx_demo_dbdata", c.leftovers)
	}
	// the partial copy is still on box, as the guard would see it
	nodes["box"].failOn = ""
	nodes["box"].volumes = map[string]wire.VolumeState{"dx_demo_dbdata": {Exists: true, Size: 2000}}
	log.mu.Lock()
	log.calls = nil
	log.mu.Unlock()
	if _, err := c.Place(context.Background(), "db", "box"); err != nil {
		t.Fatalf("second move: %v", err)
	}
	if c.placementOf("db") != "box" || len(c.leftovers) != 0 {
		t.Errorf("db on %s, leftovers %v", c.placementOf("db"), c.leftovers)
	}
}

// TestPlace_VolumeMoveCopyFails_LeftoverRemovedOnceFreed is the copy
// failing while the target still holds its partial volume: the undo tries
// again until the volume is free, rather than leaving it to block the next
// move there.
func TestPlace_VolumeMoveCopyFails_LeftoverRemovedOnceFreed(t *testing.T) {
	t.Parallel()
	c, log, nodes := moveSetup(t)
	c.leftoverWait = 5 * time.Second // three tries fit even on a loaded machine; the third succeeds at once
	nodes["laptop"].failOn = "send"
	nodes["box"].failOn, nodes["box"].failFor = "rmvol", 2 // in use twice, then free
	if _, err := c.Place(context.Background(), "db", "box"); err == nil {
		t.Fatal("want an error")
	}
	calls := strings.Join(log.calls, "\n")
	if n := strings.Count(calls, "box:rmvol dx_demo_dbdata"); n != 3 {
		t.Errorf("box:rmvol tried %d times, want 3 (two refusals, then removed):\n%s", n, calls)
	}
}

func TestPlace_VolumeMoveTargetHasData_RefusesBeforeStopping(t *testing.T) {
	t.Parallel()
	c, log, nodes := moveSetup(t)
	nodes["box"].volumes["dx_demo_dbdata"] = wire.VolumeState{Exists: true}
	_, err := c.Place(context.Background(), "db", "box")
	if err == nil || !strings.Contains(err.Error(), "--keep-aside") || !IsTaken(err) {
		t.Fatalf("err = %v, taken %v", err, IsTaken(err))
	}
	if len(log.calls) != 0 || c.placementOf("db") != "laptop" {
		t.Errorf("calls %q, placement %s", log.calls, c.placementOf("db"))
	}
	// KeepAside, the way out the app and `shift --keep-aside` offer: box's
	// data is kept under a dated name and the move goes ahead
	if _, err := c.PlaceWith(context.Background(), "db", "box", PlaceOptions{KeepAside: true}); err != nil {
		t.Fatalf("keep aside: %v", err)
	}
	if c.placementOf("db") != "box" || !strings.Contains(strings.Join(log.calls, "\n"), "box:rename dx_demo_dbdata") {
		t.Errorf("placement %s, calls:\n%s", c.placementOf("db"), strings.Join(log.calls, "\n"))
	}
}

func TestPlace_VolumeTooBigForItsSize_RefusesBeforeStopping(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		size   int64 // x-displacer.size
		data   int64 // measured on the source
		sized  bool  // the target keeps volume sizes
		refuse bool
	}{
		{"too big, sized target", 1000, 5000, true, true},
		{"fits", 5000, 5000, true, false},
		{"no size named", 0, 5000, true, false},
		{"unmeasured", 1000, -1, true, false},
		{"too big, Docker target", 1000, 5000, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, log, nodes := moveSetup(t)
			c.proj.Services["db"].Volumes[0].Size = tt.size
			nodes["laptop"].volumes["dx_demo_dbdata"] = wire.VolumeState{Exists: true, Size: tt.data}
			nodes["box"].sized = tt.sized
			_, err := c.Place(context.Background(), "db", "box")
			if got := err != nil && strings.Contains(err.Error(), "x-displacer.size"); got != tt.refuse {
				t.Fatalf("err = %v, want refused %v", err, tt.refuse)
			}
			if tt.refuse && (len(log.calls) != 0 || c.placementOf("db") != "laptop") {
				t.Errorf("calls %q, placement %s", log.calls, c.placementOf("db"))
			}
		})
	}
}

func TestPlanVolumes_Cases_WhatMoves(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		fresh      bool
		mode       string
		sameEng    bool
		oldAgent   bool
		srcMissing bool
		wantCopy   bool
		wantErr    string
		wantNote   string
	}{
		{name: "default copies", wantCopy: true},
		{name: "fresh flag", fresh: true, wantNote: "fresh"},
		{name: "fresh in compose", mode: compose.VolumesFresh, wantNote: "fresh"},
		{name: "one engine", sameEng: true, wantNote: "share one Docker engine"},
		{name: "old agent", oldAgent: true, wantErr: "redeploy"},
		{name: "never created", srcMissing: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, nodes := moveSetup(t)
			c.proj.Services["db"].VolumeMode = tt.mode
			if tt.sameEng {
				nodes["box"].engine = "e1"
			}
			nodes["box"].noVols = tt.oldAgent
			if tt.srcMissing {
				nodes["laptop"].volumes = map[string]wire.VolumeState{}
			}
			m, notes, err := c.planVolumes(context.Background(), "db", "laptop", "box", tt.fresh)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if (m != nil) != tt.wantCopy {
				t.Errorf("move = %+v, want copy %v", m, tt.wantCopy)
			}
			if tt.wantNote != "" && !strings.Contains(strings.Join(notes, " "), tt.wantNote) {
				t.Errorf("notes = %q, want %q", notes, tt.wantNote)
			}
		})
	}
}

func TestMovableVolumes_BindSharedAnonymous_NamedAndAnonymousMove(t *testing.T) {
	t.Parallel()
	p := testProject("db", "backup")
	p.Services["db"].Volumes = []compose.Volume{
		{Source: "/src", Target: "/src", Bind: true},
		{Source: "dbdata", Target: "/data"},
		{Target: "/scratch"},
		{Source: "dumps", Target: "/dumps"},
	}
	p.Services["backup"].Volumes = []compose.Volume{{Source: "dumps", Target: "/in", RO: true}}
	c := New(Deps{Project: p, Nodes: fakeNodes{local: "laptop"}})
	names, notes := c.movableVolumes("db")
	if want := []string{"dx_demo_dbdata", "dx_demo_db_anon2"}; !reflect.DeepEqual(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "shared with backup") {
		t.Errorf("notes = %q", notes)
	}
}

func TestSpecFor_VolumeOptions_MadeVolumesOnly(t *testing.T) {
	t.Parallel()
	tmpfs := wire.VolumeOptions{DriverOpts: map[string]string{"type": "tmpfs", "device": "tmpfs"}}
	labeled := wire.VolumeOptions{Labels: map[string]string{"team": "core"}}
	p := testProject("kong")
	p.Services["kong"].Volumes = []compose.Volume{
		{Source: "prefix", Target: "/var/run/kong", Made: tmpfs},
		{Source: "conf", Target: "/conf", Made: labeled},
		{Source: "data", Target: "/data"},
		{Source: "/srv", Target: "/srv", Bind: true},
	}
	got := SpecFor(p, "demo", "kong").VolumeOptions
	want := map[string]wire.VolumeOptions{"dx_demo_prefix": tmpfs, "dx_demo_conf": labeled}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("VolumeOptions = %+v, want %+v", got, want)
	}
}

func TestMovableVolumes_Tmpfs_NotCopied(t *testing.T) {
	t.Parallel()
	p := testProject("kong")
	p.Services["kong"].Volumes = []compose.Volume{
		{Source: "prefix", Target: "/var/run/kong", Made: wire.VolumeOptions{DriverOpts: map[string]string{"type": "tmpfs", "device": "tmpfs"}}},
		{Source: "data", Target: "/data", Made: wire.VolumeOptions{Labels: map[string]string{"team": "core"}}},
	}
	c := New(Deps{Project: p, Nodes: fakeNodes{local: "laptop"}})
	names, notes := c.movableVolumes("kong")
	if want := []string{"dx_demo_data"}; !reflect.DeepEqual(names, want) || len(notes) != 0 {
		t.Errorf("names = %q, notes = %q; want %q and none", names, notes, want)
	}
}

func TestValidate_VolumeOutsideDocker_OnlyHere(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		made wire.VolumeOptions
		want string // in the refusal to run it on box; "" for none
	}{
		{"plain", wire.VolumeOptions{}, ""},
		{"tmpfs", wire.VolumeOptions{DriverOpts: map[string]string{"type": "tmpfs", "device": "tmpfs"}}, ""},
		{"host path", wire.VolumeOptions{DriverOpts: map[string]string{"type": "none", "o": "bind", "device": "/srv"}}, "a host path on this machine"},
		{"nfs", wire.VolumeOptions{DriverOpts: map[string]string{"type": "nfs", "o": "addr=10.0.0.2", "device": ":/export"}}, "outside Docker"},
		{"plugin", wire.VolumeOptions{Driver: "rexray/ebs"}, "volume driver rexray/ebs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := testProject("app")
			p.Services["app"].Volumes = []compose.Volume{{Source: "data", Target: "/data", Made: tt.made}}
			if tt.want == "" { // validate would go on to ask box, which isn't there
				if why := p.Services["app"].Tied(); why != "" {
					t.Errorf("tied to this machine: %s", why)
				}
				return
			}
			c := New(Deps{Project: p, Nodes: fakeNodes{local: "laptop", paired: []string{"box"}}})
			err := c.validate(context.Background(), "app", "box")
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "only run on this machine (laptop)") {
				t.Errorf("err = %v, want a refusal naming %q", err, tt.want)
			}
		})
	}
}

func TestBinaryBytes_Units_AsWritten(t *testing.T) {
	t.Parallel()
	tests := []struct {
		n    int64
		want string
	}{
		{512, "512B"},
		{100 << 20, "100Mi"},
		{314572800, "300Mi"},
		{3 << 29, "1.5Gi"},
		{20 << 30, "20Gi"},
		{2 << 40, "2Ti"},
	}
	for _, tt := range tests {
		if got := BinaryBytes(tt.n); got != tt.want {
			t.Errorf("%d: %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestHumanBytes_Ranges_Formatted(t *testing.T) {
	t.Parallel()
	for n, want := range map[int64]string{-1: "size unknown", 999: "999 B", 1500: "1.5 kB", 45_600_000: "45.6 MB", 2_500_000_000: "2.50 GB"} {
		if got := HumanBytes(n); got != want {
			t.Errorf("HumanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

// TeamBase answers as an agent with no team base.
func (n *recNode) TeamBase(context.Context, wire.TeamBaseParams) (wire.TeamBase, error) {
	return wire.TeamBase{}, nil
}
