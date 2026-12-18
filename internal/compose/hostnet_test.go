package compose

import (
	"reflect"
	"strings"
	"testing"
)

func TestLoad_NetworkMode_HostAndNone(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, svc   string
		mode        string
		ports       []int
		published   int
		http        int
		warn        string
		hostNetwork bool
	}{
		{name: "host with ports", svc: `{image: x, network_mode: host, ports: ["18099:18099"]}`,
			mode: NetworkHost, ports: []int{18099}, http: 18099, warn: "ports aren't published with network_mode: host", hostNetwork: true},
		{name: "host with expose", svc: `{image: x, network_mode: host, expose: ["9100"]}`,
			mode: NetworkHost, ports: []int{9100}, http: 9100, hostNetwork: true},
		{name: "host with nothing", svc: `{image: x, network_mode: host}`, mode: NetworkHost, hostNetwork: true},
		{name: "none with ports", svc: `{image: x, network_mode: none, ports: ["80:80"]}`,
			mode: NetworkNone, warn: "don't apply with network_mode: none"},
		{name: "none", svc: `{image: x, network_mode: none}`, mode: NetworkNone},
		{name: "host with replicas", svc: `{image: x, network_mode: host, expose: ["80"], deploy: {replicas: 3}}`,
			mode: NetworkHost, ports: []int{80}, http: 80, warn: "replicas would hold the same ports on its machine, so it runs one container", hostNetwork: true},
		{name: "none with replicas", svc: `{image: x, network_mode: none, scale: 2}`,
			mode: NetworkNone, warn: "deploy.replicas: 2 is not applied"},
		{name: "bridge", svc: `{image: x, ports: ["80:80"]}`, ports: []int{80}, published: 1, http: 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := load(t, "services:\n  a: "+tc.svc+"\n")
			s := p.Services["a"]
			if s.NetworkMode != tc.mode || !reflect.DeepEqual(s.Ports, tc.ports) || len(s.Published) != tc.published || s.HTTPPort != tc.http {
				t.Errorf("mode %q ports %v published %v http %d, want %q %v %d %d", s.NetworkMode, s.Ports, s.Published, s.HTTPPort, tc.mode, tc.ports, tc.published, tc.http)
			}
			if s.HostNetwork() != tc.hostNetwork {
				t.Errorf("HostNetwork = %v", s.HostNetwork())
			}
			if tc.mode != "" && s.Sleep != SleepNever {
				t.Errorf("sleep = %q, want never", s.Sleep)
			}
			if tc.mode != "" && s.Replicas > 1 {
				t.Errorf("replicas %d, want one container", s.Replicas)
			}
			if tc.mode != "" && (s.Tied() != "" || s.Follows()) {
				t.Errorf("tied %q, follows %v: want neither", s.Tied(), s.Follows())
			}
			w := strings.Join(p.Warnings(), "\n")
			if (tc.warn == "") != (w == "") || !strings.Contains(w, tc.warn) {
				t.Errorf("warnings %q, want %q", w, tc.warn)
			}
		})
	}
}
