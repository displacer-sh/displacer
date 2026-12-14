package controller

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"displacer.sh/displacer/internal/defaults"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// Version makes recNode versioned: its ver, or this build.
func (n *recNode) Version(context.Context) (NodeVersion, error) {
	if n.ver == nil {
		return NodeVersion{Version: wire.This()}, nil
	}
	return *n.ver, nil
}

// olderBuild is a build with every feature but the ones named.
func olderBuild(without ...string) *NodeVersion {
	v := wire.This()
	v.Build = "0.0.9"
	v.Features = slices.DeleteFunc(slices.Clone(v.Features), func(f string) bool { return slices.Contains(without, f) })
	return &NodeVersion{Version: v}
}

func TestPlace_OlderBuildWithoutLimits_RunsWithoutThemAndWarns(t *testing.T) {
	t.Parallel()
	c, _, nodes := moveSetup(t)
	c.proj.Services["api"].Memory = 1 << 30
	nodes["box"].ver = olderBuild(wire.FeatLimits)
	res, err := c.Place(context.Background(), "api", "box")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "without its memory and CPU limits") {
		t.Errorf("notes = %q, want the dropped limits", res.Notes)
	}
	ran := nodes["box"].ran
	if len(ran) != 1 || ran[0].Memory != 0 {
		t.Fatalf("box ran %+v, want api without its memory limit", ran)
	}
	warned := slices.ContainsFunc(c.events, func(e Event) bool {
		return strings.Contains(e.Message, "warning: api runs on box without its memory and CPU limits") &&
			strings.Contains(e.Message, "0.0.9")
	})
	if !warned {
		t.Errorf("no warning in events: %+v", c.events)
	}
}

func TestPlace_OlderBuildWithoutEnvironments_RefusedBeforeStopping(t *testing.T) {
	t.Parallel()
	c, log, nodes := moveSetup(t)
	c.defaults = &defaults.File{Environment: "staging"}
	nodes["box"].ver = olderBuild(wire.FeatEnvironments)
	_, err := c.Place(context.Background(), "api", "box")
	var fe *wire.FeatureError
	if !errors.As(err, &fe) || fe.Node != "box" || fe.Feature != wire.FeatEnvironments {
		t.Fatalf("err = %v, want a refusal for box's lack of environments", err)
	}
	if !strings.Contains(err.Error(), "box runs displacer 0.0.9") && !strings.Contains(err.Error(), "it runs displacer 0.0.9") ||
		!strings.Contains(err.Error(), "needs displacer "+wire.FirstRelease+" or newer") {
		t.Errorf("err = %v, want box's build and the release that adds environments", err)
	}
	if len(log.calls) != 0 {
		t.Errorf("calls before the refusal: %q", log.calls)
	}
	if c.placementOf("api") != "laptop" {
		t.Errorf("api moved to %s", c.placementOf("api"))
	}
}

// agentLink is a RemoteNode for an agent that sends v in its handshake and
// answers MCaps with caps (if answersCaps) and every other method with
// "unknown method", as an older build does. calls counts what reached it.
func agentLink(t *testing.T, v wire.Version, answersCaps bool) (*RemoteNode, *atomic.Int32) {
	t.Helper()
	srvID, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	devID, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	got := make(chan *tunnel.Peer, 1)
	go func() {
		p, _ := tunnel.Server(b, tunnel.ServerConfig{Identity: srvID, Name: "box", Version: &v,
			Authorize: func(wire.Hello, string, bool) (tunnel.Auth, error) { return tunnel.Auth{}, nil }})
		got <- p
	}()
	dev, err := tunnel.Client(context.Background(), a, tunnel.ClientConfig{Identity: devID, Fingerprint: srvID.Fingerprint, Node: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	srv := <-got
	calls := &atomic.Int32{}
	served := make(chan struct{})
	go func() {
		srv.Serve(func(_ *tunnel.Peer, h wire.Header, c net.Conn) {
			defer func() { _ = c.Close() }()
			calls.Add(1)
			if h.Method == wire.MCaps && answersCaps {
				tunnel.Reply(c, wire.DockerCaps, nil)
				return
			}
			tunnel.Reply(c, nil, fmt.Errorf("unknown method %q", h.Method))
		})
		close(served)
	}()
	t.Cleanup(func() { _ = dev.Close(); _ = srv.Close(); <-served })
	return NewRemoteNode("box", func(string) (*tunnel.Peer, error) { return dev, nil }), calls
}

func TestRemoteNode_Stats_FeatureCheckOrTryAndSee(t *testing.T) {
	t.Parallel()
	without := olderBuild(wire.FeatStats).Version
	tests := []struct {
		name      string
		v         wire.Version
		wantCalls int32
		wantMsg   string
	}{
		{"lacks stats: refused before calling", without, 0, "box can't report its machine's CPU"},
		{"legacy: tried, unknown method", wire.Version{}, 1, "unknown method"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, calls := agentLink(t, tt.v, false)
			_, err := r.Stats(context.Background())
			if !errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("err = %v, want ErrUnsupported saying %q", err, tt.wantMsg)
			}
			if calls.Load() != tt.wantCalls {
				t.Errorf("%d calls reached the agent, want %d", calls.Load(), tt.wantCalls)
			}
		})
	}
}

func TestRemoteNode_Version_LegacyProbedOnce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		answersCaps bool
		hasLimits   bool
	}{
		{"answers caps", true, true},
		{"older still", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, calls := agentLink(t, wire.Version{}, tt.answersCaps)
			for range 2 {
				v, err := r.Version(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				if !v.Legacy() || v.Has(wire.FeatLimits) != tt.hasLimits || v.Has(wire.FeatVolumeSizes) {
					t.Errorf("version %+v: limits %v, want %v, and never volume sizes", v, v.Has(wire.FeatLimits), tt.hasLimits)
				}
			}
			if calls.Load() != 1 {
				t.Errorf("probed %d times, want once", calls.Load())
			}
		})
	}
}
