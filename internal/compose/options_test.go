package compose

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestLoad_RunOptions_Applied(t *testing.T) {
	t.Parallel()
	yes := true
	for _, tc := range []struct {
		name, svc string
		want      *wire.RunOptions
	}{
		{"none", `{image: x}`, nil},
		{"working_dir", `{image: x, working_dir: /src/app}`, &wire.RunOptions{WorkingDir: "/src/app"}},
		{"labels", `{image: x, labels: {team: web}}`, &wire.RunOptions{Labels: map[string]string{"team": "web"}}},
		{"caps", `{image: x, cap_add: [NET_ADMIN], cap_drop: [ALL]}`, &wire.RunOptions{CapAdd: []string{"NET_ADMIN"}, CapDrop: []string{"ALL"}}},
		{"privileged", `{image: x, privileged: true}`, &wire.RunOptions{Privileged: true}},
		{"devices", `{image: x, devices: ["/dev/fuse", "/dev/sda:/dev/xvda:r"]}`, &wire.RunOptions{Devices: []string{"/dev/fuse:/dev/fuse:rwm", "/dev/sda:/dev/xvda:r"}}},
		{"extra_hosts", `{image: x, extra_hosts: ["b.test:10.0.0.2", "a.test=10.0.0.1"]}`, &wire.RunOptions{ExtraHosts: []string{"a.test:10.0.0.1", "b.test:10.0.0.2"}}},
		{"tmpfs", `{image: x, tmpfs: ["/run", "/tmp:size=64m"]}`, &wire.RunOptions{Tmpfs: []string{"/run", "/tmp:size=64m"}}},
		{"tmpfs volume", `{image: x, volumes: [{type: tmpfs, target: /cache, tmpfs: {size: 1024}}]}`, &wire.RunOptions{Tmpfs: []string{"/cache:size=1024"}}},
		{"shm_size", `{image: x, shm_size: 256m}`, &wire.RunOptions{ShmSize: 256 << 20}},
		{"ulimits", `{image: x, ulimits: {nproc: 512, nofile: {soft: 1024, hard: 2048}}}`, &wire.RunOptions{Ulimits: []string{"nofile=1024:2048", "nproc=512"}}},
		{"init", `{image: x, init: true}`, &wire.RunOptions{Init: &yes}},
		{"stop", `{image: x, stop_signal: SIGINT, stop_grace_period: 30s}`, &wire.RunOptions{StopSignal: "SIGINT", StopGracePeriod: 30 * time.Second}},
		{"read_only", `{image: x, read_only: true}`, &wire.RunOptions{ReadOnly: true}},
		{"security_opt", `{image: x, security_opt: ["no-new-privileges:true"]}`, &wire.RunOptions{SecurityOpt: []string{"no-new-privileges:true"}}},
		{"sysctls", `{image: x, sysctls: {net.core.somaxconn: "1024"}}`, &wire.RunOptions{Sysctls: map[string]string{"net.core.somaxconn": "1024"}}},
		{"tty", `{image: x, tty: true, stdin_open: true}`, &wire.RunOptions{Tty: true, StdinOpen: true}},
		{"hostname", `{image: x, hostname: box}`, &wire.RunOptions{Hostname: "box"}},
		{"platform", `{image: x, platform: linux/arm64}`, &wire.RunOptions{Platform: "linux/arm64"}},
		{"pull always", `{image: x, pull_policy: always}`, &wire.RunOptions{PullPolicy: wire.PullAlways}},
		{"pull missing", `{image: x, pull_policy: if_not_present}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := load(t, "services:\n  a: "+tc.svc+"\n").Services["a"].Run
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("run = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestLoad_CantApply_Refused(t *testing.T) {
	t.Parallel()
	for name, svc := range map[string]string{
		"external secret": "{image: x, secrets: [e]}",
		"network_mode":    "{image: x, network_mode: 'container:abc'}",
		"pid":             "{image: x, pid: host}",
		"ipc service":     "{image: x, ipc: 'service:b'}",
		"volumes_from":    "{image: x, volumes_from: [b]}",
		"gpus":            "{image: x, gpus: all}",
		"post_start":      "{image: x, post_start: [{command: [echo]}]}",
		"npipe volume":    "{image: x, volumes: [{type: npipe, source: a, target: b}]}",
		"displacer label": "{image: x, labels: {io.displacer.project: other}}",
		"bad platform":    "{image: x, platform: 'linux/'}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := filepath.Join(t.TempDir(), "compose.yaml")
			yml := "services:\n  a: " + svc + "\n  b: {image: y}\nsecrets: {s: {file: ./s}, e: {external: true}}\n"
			if err := os.WriteFile(f, []byte(yml), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(f); err == nil || !strings.Contains(err.Error(), "service a") {
				t.Errorf("err = %v, want a refusal for service a", err)
			}
		})
	}
}

func TestLoad_Unapplied_Warned(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, svc, want string }{
		{"dns", "{image: x, dns: 1.1.1.1}", "dns is not applied"},
		{"logging", "{image: x, logging: {driver: syslog}}", "logging is not applied"},
		{"restart", "{image: x, restart: 'no'}", "restart (displacer restarts"},
		{"networks", "{image: x, networks: [back]}", "networks (every service"},
		{"build ssh", "{build: {context: ., ssh: [default]}}", "build.ssh is not applied"},
		{"aliased link", "{image: x, links: ['b:db']}", "links is not applied"},
		{"pull daily", "{image: x, pull_policy: daily}", "pull_policy daily is applied as missing"},
		{"udp port", "{image: x, ports: ['5000:5000/udp', '5000:5000']}", "ports 5000/udp is not published"},
		{"udp expose", "{image: x, expose: ['53/udp']}", "expose 53/udp is left out"},
		{"no replicas", "{image: x, deploy: {replicas: 0}}", "deploy.replicas: 0 (it runs one container) is not applied"},
		{"range short of the replicas", "{image: x, deploy: {replicas: 3}, ports: ['8080-8081:80']}", "ports 8080-8081:80 gives 2 of its 3 replicas a host port"},
		{"file secret mode with read_only", "{image: x, read_only: true, secrets: [{source: s, mode: 0400}]}", "secrets s: uid, gid and mode aren't applied with read_only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := load(t, "services:\n  a: "+tc.svc+"\n  b: {image: y}\nnetworks: {back: {}}\nvolumes: {v: {}}\nsecrets: {s: {file: ./s}}\n")
			got := strings.Join(p.Warnings(), "\n")
			if !strings.Contains(got, "service a: "+tc.want) {
				t.Errorf("warnings = %q, want one with %q", got, tc.want)
			}
		})
	}
}

func TestLoad_PlainService_NoWarnings(t *testing.T) {
	t.Parallel()
	p := load(t, "services:\n  a: {image: x, restart: unless-stopped, links: [b]}\n  b: {image: y}\n")
	if w := p.Warnings(); len(w) > 0 {
		t.Errorf("warnings = %q, want none", w)
	}
}

func TestLoad_HealthcheckStart_AppliedWithoutWarning(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, hc                string
		startPeriod, startEvery time.Duration
	}{
		{"none", "{test: [CMD, 'true'], interval: 3s}", 0, 0},
		{"start_period", "{test: [CMD, 'true'], interval: 3s, retries: 5, start_period: 30s}", 30 * time.Second, 0},
		{"both", "{test: [CMD, 'true'], start_period: 1m, start_interval: 2s}", time.Minute, 2 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := load(t, "services:\n  a: {image: x, healthcheck: "+tc.hc+"}\n")
			h := p.Services["a"].Healthcheck
			if h == nil || h.StartPeriod != tc.startPeriod || h.StartInterval != tc.startEvery {
				t.Errorf("healthcheck = %+v, want start period %s and interval %s", h, tc.startPeriod, tc.startEvery)
			}
			if w := p.Warnings(); len(w) > 0 {
				t.Errorf("warnings = %q, want none", w)
			}
		})
	}
}

func TestLoad_BuildArgsAndTarget_Applied(t *testing.T) {
	t.Setenv("FROM_ENV", "yes")
	for _, tc := range []struct {
		name, build string
		args        map[string]string
		target      string
	}{
		{"none", "{context: .}", nil, ""},
		{"map", "{context: ., args: {A: one, B: ''}}", map[string]string{"A": "one", "B": ""}, ""},
		{"list, from the environment, unset dropped", "{context: ., args: [A=one, FROM_ENV, UNSET_HERE]}", map[string]string{"A": "one", "FROM_ENV": "yes"}, ""},
		{"target", "{context: ., target: dev}", nil, "dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := load(t, "services:\n  a: {build: "+tc.build+"}\n")
			b := p.Services["a"].Build
			if !reflect.DeepEqual(b.Args, tc.args) || b.Target != tc.target {
				t.Errorf("args %v target %q, want %v %q", b.Args, b.Target, tc.args, tc.target)
			}
			if w := p.Warnings(); len(w) > 0 {
				t.Errorf("warnings = %q, want none", w)
			}
		})
	}
}
