package node

import (
	"context"
	"net"
	"slices"
	"strconv"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestRunService_NetworkMode_OutsideTheProjectNetwork(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode    string
		exposed []string
	}{
		{"host", []string{"18099/tcp"}},
		{"none", nil},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Parallel()
			f, d := newFakeDocker(t)
			r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
			s := wire.ServiceSpec{Project: "demo", Service: "mon", Image: "x", NetworkMode: tc.mode, Sleep: "never"}
			if tc.mode == "host" {
				s.Ports = []int{18099}
			}
			if err := r.RunService(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			if len(f.created) != 1 {
				t.Fatalf("created %+v", f.created)
			}
			c := f.created[0]
			if c.NetworkMode != tc.mode || len(c.Networks) != 0 || c.Labels[LabelNetworkMode] != tc.mode || !slices.Equal(c.Exposed, tc.exposed) {
				t.Errorf("created %+v: want network mode %s, no networks, exposed %v", c, tc.mode, tc.exposed)
			}
		})
	}
}

func TestHostPorts_OnlyAnotherListenerTakesAPort(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	busy := ln.Addr().(*net.TCPAddr).Port
	free := freePort(t)
	hex := strconv.FormatInt(int64(busy), 16)
	for _, tc := range []struct {
		name    string
		holder  map[string]string // labels of a container on the engine, nil for none
		running bool
		scan    string // what listenScript prints in it: "" can't tell
		want    []int
	}{
		{"something else listens", nil, false, "", []int{busy}},
		{"its own copy listens there", hostLabels("demo", busy), true, hex + "\nscan-done\n", nil},
		{"its own copy doesn't, something else does", hostLabels("demo", busy), true, "scan-done\n", []int{busy}},
		{"its own copy, unreadable", hostLabels("demo", busy), true, "", nil},
		{"its own under an owner's prefix", hostLabels("0123456789abcdef.demo", busy), true, hex + "\nscan-done\n", nil},
		{"its own copy, stopped", hostLabels("demo", busy), false, "", []int{busy}},
		{"another project's", hostLabels("other", busy), true, hex + "\nscan-done\n", []int{busy}},
	} {
		t.Run(tc.name, func(t *testing.T) { // not parallel: each check binds free for a moment
			f, d := newFakeDocker(t)
			if tc.holder != nil {
				f.add("holder", tc.holder, tc.running)
			}
			f.execOut = func(string, []string) string { return tc.scan }
			r := New(d, "box", nil, Options{})
			got, err := r.HostPorts(context.Background(), wire.HostPortsParams{Project: "demo", Service: "mon", Ports: []int{free, busy}})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.Taken, tc.want) {
				t.Errorf("taken %v, want %v", got.Taken, tc.want)
			}
		})
	}
}

// hostLabels are the labels of project's host-networked mon on port.
func hostLabels(project string, port int) map[string]string {
	return map[string]string{LabelProject: project, LabelService: "mon", LabelNetworkMode: "host", LabelPorts: strconv.Itoa(port)}
}

// freePort is a port nothing listens on, as of now.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return p
}
