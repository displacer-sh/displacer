package node

import (
	"context"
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
