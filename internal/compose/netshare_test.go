package compose

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoad_NetworkOfService_FollowsAndDependsOnIt(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  server: {image: x, ports: ["8000:8000"]}
  dashboard: {image: y, network_mode: "service:server"}
  init: {image: z}
  api: {image: w, depends_on: {init: {condition: service_completed_successfully}}}
`)
	d := p.Services["dashboard"]
	if d.NetworkOf != "server" || !reflect.DeepEqual(d.DependsOn, []string{"server"}) || !d.Follows() {
		t.Errorf("dashboard = networkOf %q, depends %v, follows %v", d.NetworkOf, d.DependsOn, d.Follows())
	}
	if w := p.Warnings(); len(w) > 0 {
		t.Errorf("warnings %q, want none", w)
	}
	for name, want := range map[string]string{"dashboard": "server", "server": "server", "init": "api", "api": "api"} {
		if got := p.Leader(name); got != want {
			t.Errorf("Leader(%s) = %s, want %s", name, got, want)
		}
	}
	if got := p.NetworkSharers("server"); !reflect.DeepEqual(got, []string{"dashboard"}) {
		t.Errorf("NetworkSharers = %v", got)
	}
}

func TestLoad_NetworkOf_RefusedWhereItCantRun(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, services, want string }{
		{"shares a host-networked one", "a: {image: x, network_mode: \"service:b\"}\n  b: {image: x, network_mode: host}", "give a network_mode host too"},
		{"container", `a: {image: x, network_mode: "container:abc"}`, "network_mode container:abc"},
		{"chain", "a: {image: x, network_mode: \"service:b\"}\n  b: {image: x, network_mode: \"service:c\"}\n  c: {image: x}", "shares c's network itself"},
		{"ports", "a: {image: x, network_mode: \"service:b\", expose: [\"80\"]}\n  b: {image: x}", "no ports of its own"},
		{"hostname", "a: {image: x, network_mode: \"service:b\", hostname: h}\n  b: {image: x}", "hostname and extra_hosts belong on b"},
		{"named volume", "a: {image: x, network_mode: \"service:b\", volumes: [\"v:/v\"]}\n  b: {image: x}", "named volumes can't come along"},
		{"job", "a: {image: x, network_mode: \"service:b\"}\n  b: {image: x}\n  c: {image: x, depends_on: {a: {condition: service_completed_successfully}}}", "one-shot job"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := filepath.Join(t.TempDir(), "compose.yaml")
			if err := os.WriteFile(f, []byte("services:\n  "+tc.services+"\nvolumes: {v: {}}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(f); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
