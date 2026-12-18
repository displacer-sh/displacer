package policy

import (
	"reflect"
	"testing"
)

func mustParse(t *testing.T, y string) Policy {
	t.Helper()
	p, err := Parse([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

const rich = `
groups:
  backend: [alice@acme.dev, group:oncall]
  oncall: [github:bob, p-carol]
grants:
  - who: [group:backend]
    machines: [tag:env:dev]
    environments: [dev]
    can: [run, logs, exec, ports]
  - who: [person:dave@acme.dev]
    machines: [machine:big]
    environments: ['*']
    can: [deploy]
  - who: [person:p-erin]
    machines: ['*']
    can: [logs]
  - who: ['*']
    machines: [tag:gpu]
    environments: [ml]
    can: [ports]
  - who: [role:viewer]
    machines: ['*']
    environments: ['*']
    can: [logs]
`

func TestAllows_Selectors_MatchAsDocumented(t *testing.T) {
	t.Parallel()
	p := mustParse(t, rich)
	devBox := Target{Machine: "devbox", Tags: []string{"env:dev"}, Env: "dev"}
	tests := []struct {
		name string
		s    Subject
		t    Target
		c    string
		want bool
	}{
		{"group by identity", Subject{Person: "p-alice", Identity: "alice@acme.dev", Role: Member}, devBox, Exec, true},
		{"group identity ignores case", Subject{Person: "p-alice", Identity: "Alice@Acme.dev", Role: Member}, devBox, Exec, true},
		{"nested group by identity", Subject{Person: "p-bob", Identity: "github:bob", Role: Member}, devBox, Run, true},
		{"nested group by person ID", Subject{Person: "p-carol", Identity: "carol@acme.dev", Role: Member}, devBox, Logs, true},
		{"not in group", Subject{Person: "p-zed", Identity: "zed@acme.dev", Role: Member}, devBox, Run, false},
		{"group capability not granted", Subject{Person: "p-alice", Identity: "alice@acme.dev", Role: Member}, devBox, Deploy, false},
		{"tag missing", Subject{Identity: "alice@acme.dev", Role: Member}, Target{Machine: "devbox", Tags: []string{"env:prod"}, Env: "dev"}, Run, false},
		{"tag among several", Subject{Identity: "alice@acme.dev", Role: Member}, Target{Machine: "devbox", Tags: []string{"gpu", "env:dev"}, Env: "dev"}, Run, true},
		{"env not listed", Subject{Identity: "alice@acme.dev", Role: Member}, Target{Machine: "devbox", Tags: []string{"env:dev"}, Env: "prod"}, Run, false},
		{"named env, no env target", Subject{Identity: "alice@acme.dev", Role: Member}, Target{Machine: "devbox", Tags: []string{"env:dev"}}, Run, false},
		{"person by identity, machine name", Subject{Person: "p-dave", Identity: "dave@acme.dev", Role: Member}, Target{Machine: "big", Env: "prod"}, Deploy, true},
		{"env star, no env target", Subject{Identity: "dave@acme.dev", Role: Member}, Target{Machine: "big"}, Deploy, true},
		{"other machine name", Subject{Identity: "dave@acme.dev", Role: Member}, Target{Machine: "small", Env: "prod"}, Deploy, false},
		{"empty machine never matches name", Subject{Identity: "dave@acme.dev", Role: Member}, Target{Env: "prod"}, Deploy, false},
		{"no envs, no env target", Subject{Person: "p-erin", Role: Member}, Target{Machine: "x"}, Logs, true},
		{"no envs, env target", Subject{Person: "p-erin", Role: Member}, Target{Machine: "x", Env: "dev"}, Logs, false},
		{"everyone on gpu", Subject{Person: "anyone", Role: Member}, Target{Machine: "g", Tags: []string{"gpu"}, Env: "ml"}, Ports, true},
		{"everyone includes viewers", Subject{Person: "v", Role: Viewer}, Target{Machine: "g", Tags: []string{"gpu"}, Env: "ml"}, Ports, true},
		{"no grant", Subject{Person: "anyone", Role: Member}, Target{Machine: "g", Env: "ml"}, Run, false},
		{"empty subject", Subject{}, devBox, Run, false},
		{"unknown capability", Subject{Role: Owner}, devBox, "fly", false},
		{"owner anything", Subject{Person: "o", Role: Owner}, Target{Machine: "prod1", Env: "prod"}, Deploy, true},
		{"admin anything", Subject{Person: "a", Role: Admin}, Target{}, Exec, true},
		{"viewer granted logs", Subject{Person: "v", Role: Viewer}, Target{Machine: "x", Env: "prod"}, Logs, true},
		{"viewer not granted run", Subject{Person: "v", Role: Viewer}, Target{Machine: "x", Env: "prod"}, Run, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := p.Allows(tt.s, tt.t, tt.c); got != tt.want {
				t.Fatalf("Allows = %v, want %v (%s)", got, tt.want, p.Explain(tt.s, tt.t, tt.c))
			}
		})
	}
}

func TestAllows_ViewerGrantedViaPerson_ExecAndDeployRefused(t *testing.T) {
	t.Parallel()
	p := mustParse(t, `
grants:
  - who: [person:v@acme.dev, '*']
    machines: ['*']
    environments: ['*']
    can: [run, exec, deploy]
`)
	v := Subject{Person: "p-v", Identity: "v@acme.dev", Role: Viewer}
	tests := []struct {
		c    string
		want bool
	}{{Run, true}, {Exec, false}, {Deploy, false}}
	for _, tt := range tests {
		t.Run(tt.c, func(t *testing.T) {
			t.Parallel()
			if got := p.Allows(v, Target{Machine: "m", Env: "dev"}, tt.c); got != tt.want {
				t.Fatalf("Allows(%s) = %v, want %v", tt.c, got, tt.want)
			}
		})
	}
}

func TestEnvironments_BySubject_RunEnvironments(t *testing.T) {
	t.Parallel()
	p := mustParse(t, `
grants:
  - who: [role:member]
    machines: ['*']
    environments: [staging, dev]
    can: [run]
  - who: [person:p-a]
    machines: [tag:x]
    environments: [dev, qa]
    can: [run, logs]
  - who: [person:p-a]
    machines: ['*']
    environments: [prod]
    can: [logs]
  - who: [person:p-b]
    machines: ['*']
    environments: ['*']
    can: [run]
`)
	tests := []struct {
		name string
		s    Subject
		want []string
	}{
		{"member", Subject{Person: "p-z", Role: Member}, []string{"dev", "staging"}},
		{"member with own grant", Subject{Person: "p-a", Role: Member}, []string{"dev", "qa", "staging"}},
		{"star", Subject{Person: "p-b", Role: Viewer}, []string{"*"}},
		{"admin", Subject{Role: Admin}, []string{"*"}},
		{"viewer", Subject{Person: "p-v", Role: Viewer}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := p.Environments(tt.s); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Environments = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestExplain_AllowAndDeny_PlainSentence(t *testing.T) {
	t.Parallel()
	p := mustParse(t, rich)
	tests := []struct {
		name string
		s    Subject
		t    Target
		c    string
		want string
	}{
		{"by grant", Subject{Identity: "alice@acme.dev", Role: Member}, Target{Machine: "devbox", Tags: []string{"env:dev"}, Env: "dev"}, Run,
			"Allowed by grant 1, which gives group:backend run, logs, exec, ports on tag:env:dev in dev."},
		{"by grant star", Subject{Person: "x", Role: Member}, Target{Machine: "g", Tags: []string{"gpu"}, Env: "ml"}, Ports,
			"Allowed by grant 4, which gives everyone ports on tag:gpu in ml."},
		{"no env grant", Subject{Person: "p-erin", Role: Member}, Target{Machine: "x"}, Logs,
			"Allowed by grant 3, which gives person:p-erin logs on any machine with no environment."},
		{"admin", Subject{Role: Admin}, Target{}, Deploy, "Allowed: an admin may do everything."},
		{"owner", Subject{Role: Owner}, Target{}, Exec, "Allowed: an owner may do everything."},
		{"no grant", Subject{Identity: "zed@acme.dev", Role: Member}, Target{Machine: "devbox", Env: "prod"}, Run,
			"Denied: no grant gives zed@acme.dev (member) run on machine devbox in environment prod."},
		{"no grant, no env", Subject{Person: "p-zed"}, Target{}, Logs,
			"Denied: no grant gives p-zed logs on this machine outside any environment."},
		{"viewer exec", Subject{Person: "v", Role: Viewer}, Target{Machine: "m"}, Exec, "Denied: viewers may never exec."},
		{"bad capability", Subject{Role: Member}, Target{}, "fly", `Denied: "fly" is not a capability.`},
		{"no host", Subject{Identity: "zed@acme.dev", Role: Member}, Target{Machine: "devbox", Env: "dev"}, Host,
			"Denied: no grant gives zed@acme.dev (member) host on machine devbox."},
		{"viewer host", Subject{Person: "v", Role: Viewer}, Target{Machine: "m"}, Host, "Denied: viewers may never have host."},
		{"admin host", Subject{Role: Admin}, Target{}, Host, "Allowed: an admin may do everything."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := p.Explain(tt.s, tt.t, tt.c); got != tt.want {
				t.Fatalf("Explain =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestAllows_HostGrant_MachineOnlyAnyEnvironment(t *testing.T) {
	t.Parallel()
	p := mustParse(t, `
grants:
  - who: [person:p-alice]
    machines: [machine:alice-box]
    environments: [dev]
    can: [run, host]
  - who: [role:member]
    machines: ["*"]
    can: [run]
`)
	alice := Subject{Person: "p-alice", Role: Member}
	bob := Subject{Person: "p-bob", Role: Member}
	tests := []struct {
		name string
		s    Subject
		t    Target
		want bool
	}{
		{"granted, its env", alice, Target{Machine: "alice-box", Env: "dev"}, true},
		{"granted, other env", alice, Target{Machine: "alice-box", Env: "staging"}, true},
		{"granted, no env", alice, Target{Machine: "alice-box"}, true},
		{"other machine", alice, Target{Machine: "shared"}, false},
		{"run alone isn't host", bob, Target{Machine: "alice-box"}, false},
		{"owner always", Subject{Role: Owner}, Target{Machine: "shared"}, true},
		{"viewer never", Subject{Person: "p-alice", Role: Viewer}, Target{Machine: "alice-box"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := p.Allows(tt.s, tt.t, Host); got != tt.want {
				t.Fatalf("Allows(host) = %v, want %v", got, tt.want)
			}
		})
	}
}
