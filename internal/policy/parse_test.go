package policy

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

const sample = `
groups:
  backend: [alice@acme.dev, group:oncall]
  oncall: [github:bob, p-carol]
grants:
  - who: [group:backend]
    machines: [tag:env:dev]
    environments: [dev]
    can: [run, logs, exec, ports]
  - who: [role:member]
    machines: [tag:env:dev]
    environments: [dev]
    can: [run]
`

func TestParse_Sample_Decodes(t *testing.T) {
	t.Parallel()
	p, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Groups) != 2 || len(p.Grants) != 2 {
		t.Fatalf("got %+v", p)
	}
	if got := p.Grants[0].Can; !reflect.DeepEqual(got, []string{Run, Logs, Exec, Ports}) {
		t.Fatalf("can = %v", got)
	}
}

func TestParse_Empty_ZeroPolicy(t *testing.T) {
	t.Parallel()
	p, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Grants) != 0 || len(p.Groups) != 0 {
		t.Fatalf("got %+v", p)
	}
}

func TestParse_Invalid_ErrorSaysWhere(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{"unknown top field", "grantz: []", "grantz"},
		{"unknown grant field", "grants:\n- who: ['*']\n  machines: ['*']\n  can: [run]\n  when: always", "when"},
		{"unknown capability", "grants:\n- who: ['*']\n  machines: ['*']\n  can: [fly]", `grant 1: can: unknown capability "fly"`},
		{"unknown who prefix", "grants:\n- who: [team:x]\n  machines: ['*']\n  can: [run]", `grant 1: who: unknown selector "team:x"`},
		{"unknown role", "grants:\n- who: [role:boss]\n  machines: ['*']\n  can: [run]", `grant 1: who: unknown role "boss"`},
		{"empty person", "grants:\n- who: ['person:']\n  machines: ['*']\n  can: [run]", "grant 1: who: person:"},
		{"unknown machine prefix", "grants:\n- who: ['*']\n  machines: [host:x]\n  can: [run]", `grant 1: machines: unknown selector "host:x"`},
		{"empty tag", "grants:\n- who: ['*']\n  machines: ['tag:']\n  can: [run]", "grant 1: machines: tag:"},
		{"empty machine", "grants:\n- who: ['*']\n  machines: ['machine:']\n  can: [run]", "grant 1: machines: machine:"},
		{"empty env name", "grants:\n- who: ['*']\n  machines: ['*']\n  environments: ['']\n  can: [run]", "grant 1: environments: empty name"},
		{"empty who", "grants:\n- machines: ['*']\n  can: [run]", "grant 1: who is empty"},
		{"empty machines", "grants:\n- who: ['*']\n  can: [run]", "grant 1: machines is empty"},
		{"empty can", "grants:\n- who: ['*']\n  machines: ['*']", "grant 1: can is empty"},
		{"second grant counted", "grants:\n- who: ['*']\n  machines: ['*']\n  can: [run]\n- who: ['*']\n  machines: ['*']\n  can: []", "grant 2: can is empty"},
		{"unknown group in grant", "grants:\n- who: [group:ops]\n  machines: ['*']\n  can: [run]", `grant 1: who: unknown group "ops"`},
		{"unknown group in group", "groups:\n  a: [group:b]", `group a: unknown group "b"`},
		{"duplicate group", "groups:\n  a: [x]\n  a: [y]", "already defined"},
		{"group cycle", "groups:\n  a: [group:b]\n  b: [group:a]", "groups contain each other: a -> b -> a"},
		{"group self", "groups:\n  a: [group:a]", "a -> a"},
		{"empty member", "groups:\n  a: ['']", "group a: empty member"},
		{"group name with colon", "groups:\n  'a:b': [x]", "has no colon"},
		{"viewer exec", "grants:\n- who: [role:viewer]\n  machines: ['*']\n  can: [exec]", "exec may never be granted to viewers"},
		{"viewer deploy", "grants:\n- who: [role:member, role:viewer]\n  machines: ['*']\n  can: [logs, deploy]", "deploy may never be granted to viewers"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Parse([]byte(tt.yaml))
			if err == nil {
				t.Fatalf("no error, want %q", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestPolicy_RoundTrip_JSONAndYAMLEqual(t *testing.T) {
	t.Parallel()
	p, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	j, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var fromJSON Policy
	if err := json.Unmarshal(j, &fromJSON); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p, fromJSON) {
		t.Fatalf("json round trip:\n%+v\n%+v", p, fromJSON)
	}
	y, err := yaml.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	fromYAML, err := Parse(y)
	if err != nil {
		t.Fatalf("%v\n%s", err, y)
	}
	if !reflect.DeepEqual(p, fromYAML) {
		t.Fatalf("yaml round trip:\n%+v\n%+v", p, fromYAML)
	}
}

func TestDefault_Validates_MembersDevAndNoEnv(t *testing.T) {
	t.Parallel()
	d := Default()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	member := Subject{Person: "p1", Identity: "m@acme.dev", Role: Member}
	tests := []struct {
		name string
		s    Subject
		t    Target
		c    string
		want bool
	}{
		{"member run dev", member, Target{Machine: "devbox", Env: "dev"}, Run, true},
		{"member exec dev", member, Target{Machine: "devbox", Env: "dev"}, Exec, true},
		{"member ports dev", member, Target{Machine: "gpu1", Tags: []string{"gpu"}, Env: "dev"}, Ports, true},
		{"member logs dev", member, Target{Machine: "devbox", Env: "dev"}, Logs, true},
		{"member deploy dev", member, Target{Machine: "devbox", Env: "dev"}, Deploy, false},
		{"member run prod", member, Target{Machine: "devbox", Env: "prod"}, Run, false},
		{"member run no env", member, Target{Machine: "devbox"}, Run, true},
		{"viewer logs dev", Subject{Person: "v", Role: Viewer}, Target{Machine: "devbox", Env: "dev"}, Logs, false},
		{"admin deploy prod", Subject{Person: "a", Role: Admin}, Target{Machine: "devbox", Env: "prod"}, Deploy, true},
		{"owner exec prod", Subject{Person: "o", Role: Owner}, Target{Machine: "devbox", Env: "prod"}, Exec, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := d.Allows(tt.s, tt.t, tt.c); got != tt.want {
				t.Fatalf("Allows = %v, want %v (%s)", got, tt.want, d.Explain(tt.s, tt.t, tt.c))
			}
		})
	}
}
