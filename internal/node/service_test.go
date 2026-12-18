package node

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

func TestRunService_User_ReachesTheContainerConfig(t *testing.T) {
	tests := []struct {
		name, user string
	}{
		{"unset is the image's", ""},
		{"uid", "65532"},
		{"uid and gid", "1000:1000"},
		{"name", "node"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, d := newFakeDocker(t)
			r := New(d, "box", nil, Options{Owned: true, ReadyTimeout: 5 * time.Second,
				OwnerOf: func(*tunnel.Peer) string { return alice }})
			dev, _ := link(t, r)
			spec := wire.ServiceSpec{Project: "demo", Service: "api", Image: "x", User: tt.user}
			if err := dev.Call(context.Background(), wire.MRunService, spec, nil); err != nil || len(f.created) != 1 {
				t.Fatalf("err %v, created %d", err, len(f.created))
			}
			if got := f.created[0].User; got != tt.user {
				t.Errorf("container user %q, want %q", got, tt.user)
			}
		})
	}
}

func TestRunService_ImageExposes_PublishedAndReported(t *testing.T) {
	tests := []struct {
		name     string
		declared []int
		exposed  []string // nil: the image is pulled and says nothing
		want     []int
	}{
		{"declared none, image exposes one", nil, []string{"5432/tcp"}, []int{5432}},
		{"both, udp left out", []int{8080}, []string{"80/tcp", "53/udp", "8080/tcp"}, []int{80, 8080}},
		{"image says nothing: declared only", []int{8080}, nil, []int{8080}},
		{"neither", nil, []string{}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, d := newFakeDocker(t)
			if tt.exposed != nil {
				f.images["x"] = true
				f.exposed = map[string][]string{"x": tt.exposed}
			}
			r := New(d, "box", nil, Options{Owned: true, ReadyTimeout: 5 * time.Second,
				OwnerOf: func(*tunnel.Peer) string { return alice }})
			dev, _ := link(t, r)
			spec := wire.ServiceSpec{Project: "demo", Service: "db", Image: "x", Pull: true, Ports: tt.declared}
			if err := dev.Call(context.Background(), wire.MRunService, spec, nil); err != nil || len(f.created) != 1 {
				t.Fatalf("err %v, created %d", err, len(f.created))
			}
			var published []int
			for _, p := range f.created[0].Exposed {
				n, _ := strconv.Atoi(strings.TrimSuffix(p, "/tcp"))
				published = append(published, n)
			}
			slices.Sort(published)
			if !slices.Equal(published, tt.want) {
				t.Errorf("published %v, want %v", published, tt.want)
			}
			var got []wire.ContainerState
			if err := dev.Call(context.Background(), wire.MStatus, wire.Ref{Project: "demo"}, &got); err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || !slices.Equal(got[0].Ports, tt.want) {
				t.Errorf("status %+v, want ports %v", got, tt.want)
			}
		})
	}
}
