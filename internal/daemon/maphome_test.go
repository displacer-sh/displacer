package daemon

import (
	"testing"

	"displacer.sh/displacer/internal/controller"
)

func TestMapHome_Placements_SayWhichWay(t *testing.T) {
	st := func(svcs ...controller.ServiceStatus) controller.Status {
		return controller.Status{State: controller.StateUp, Services: svcs}
	}
	tests := []struct {
		name     string
		base     controller.Status
		overlays []controller.Status
		want     string
	}{
		{"all here", st(controller.ServiceStatus{Service: "db", Placement: "laptop"}), nil, ""},
		{"base away", st(controller.ServiceStatus{Service: "db", Placement: "devbox"}), nil, "offline"},
		{"came home", st(controller.ServiceStatus{Service: "db", Placement: "laptop", Away: "devbox"}), nil, "online"},
		{"unforked overlay service", st(controller.ServiceStatus{Service: "db", Placement: "laptop"}),
			[]controller.Status{st(controller.ServiceStatus{Service: "db", Placement: "devbox"})}, ""},
		{"fork away", st(controller.ServiceStatus{Service: "db", Placement: "laptop"}),
			[]controller.Status{st(controller.ServiceStatus{Service: "api", Placement: "devbox", Forked: true})}, "offline"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := mapInputs{in: Info{Node: "laptop"}, base: tt.base, overlays: tt.overlays}
			if got := mapHome(src); got != tt.want {
				t.Fatalf("mapHome = %q, want %q", got, tt.want)
			}
		})
	}
}
