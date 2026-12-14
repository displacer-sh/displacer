package cli

import (
	"reflect"
	"testing"

	"displacer.sh/displacer/internal/controller"
)

func TestPortLines_Services_PrintAddresses(t *testing.T) {
	t.Parallel()
	st := controller.Status{ID: "demo.feat", Services: []controller.ServiceStatus{
		{Service: "api", HostPorts: []controller.HostPort{{Container: 8080, IP: "127.0.0.1", Host: 41234}}},
		{Service: "web", HostPorts: []controller.HostPort{
			{Container: 80, IP: "127.0.0.1", Host: 18000}, {Container: 443, IP: "127.0.0.1", Host: 18443}}},
		{Service: "worker"},
	}}
	tests := []struct {
		svc   string
		port  int
		want  []string
		fails bool
	}{
		{"api", 0, []string{"127.0.0.1:41234"}, false},
		{"api", 8080, []string{"127.0.0.1:41234"}, false},
		{"api", 9000, nil, true},
		{"web", 0, []string{"80 -> 127.0.0.1:18000", "443 -> 127.0.0.1:18443"}, false},
		{"web", 443, []string{"127.0.0.1:18443"}, false},
		{"worker", 0, nil, true},
		{"nope", 0, nil, true},
	}
	for _, tt := range tests {
		got, err := portLines(st, tt.svc, tt.port)
		if (err != nil) != tt.fails || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("portLines(%s, %d) = %v, %v; want %v (fails=%v)", tt.svc, tt.port, got, err, tt.want, tt.fails)
		}
	}
}
