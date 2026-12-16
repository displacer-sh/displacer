package daemon

import (
	"testing"

	"displacer.sh/displacer/internal/controller"
)

func TestMapContainerOf_Followers_FixedWithWhy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		svc  controller.ServiceStatus
		want string
	}{
		{"free", controller.ServiceStatus{Service: "api"}, ""},
		{"team base", controller.ServiceStatus{Service: "api", Team: "acme"}, "team acme's base"},
		{"shares a network", controller.ServiceStatus{Service: "dashboard", NetworkOf: "server"}, "shares server's network"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := mapContainerOf(tc.svc, "id", "base", "").Fixed; got != tc.want {
				t.Errorf("Fixed = %q, want %q", got, tc.want)
			}
		})
	}
}
