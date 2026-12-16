package node

import (
	"context"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestRunService_NetworkOf_JoinsItsContainer(t *testing.T) {
	f, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
	ctx := context.Background()
	server := wire.ServiceSpec{Project: "demo", Service: "server", Image: "x", Ports: []int{8000}}
	dash := wire.ServiceSpec{Project: "demo", Service: "dashboard", Image: "y", NetworkOf: "server", DependsOn: []string{"server"}}
	for _, s := range []wire.ServiceSpec{server, dash} {
		if err := r.RunService(ctx, s); err != nil {
			t.Fatalf("%s: %v", s.Service, err)
		}
	}
	if len(f.created) != 2 {
		t.Fatalf("created %+v", f.created)
	}
	srv, dc := f.created[0], f.created[1]
	if srv.NetworkMode == dc.NetworkMode || len(srv.Networks) != 1 {
		t.Errorf("server's network mode %q on %v: want its own network", srv.NetworkMode, srv.Networks)
	}
	if dc.NetworkMode != "container:"+srv.Name || len(dc.Networks) != 0 || dc.Labels[LabelNetworkOf] != "server" {
		t.Errorf("dashboard %+v: want container:%s, no network of its own, the networkof label", dc, srv.Name)
	}
}
