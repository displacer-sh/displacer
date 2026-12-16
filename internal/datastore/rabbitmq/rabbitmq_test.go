package rabbitmq

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/datastoretest"
)

func TestEngine_Conformance(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, image string
		env         []string
		rewrites    []datastoretest.Rewrite
	}{
		{"official", "rabbitmq:4.2.5-management",
			[]string{"RABBITMQ_DEFAULT_VHOST=app", "RABBITMQ_DEFAULT_USER=app", "RABBITMQ_DEFAULT_PASS=pw"},
			[]datastoretest.Rewrite{
				{In: "amqp://app:pw@rabbit:5672/app", Want: "amqp://app:pw@rabbit:5672/app__feat_x"},
				{In: "amqps://app:pw@rabbit:5671/app?heartbeat=30", Want: "amqps://app:pw@rabbit:5671/app__feat_x?heartbeat=30"},
			}},
		{"default vhost", "rabbitmq:4.2.5-management", nil,
			[]datastoretest.Rewrite{
				{In: "amqp://guest:guest@rabbit:5672/%2F", Want: "amqp://guest:guest@rabbit:5672/root__feat_x"},
				{In: "amqp://guest:guest@rabbit:5672", Want: "amqp://guest:guest@rabbit:5672/root__feat_x"},
				{In: "amqp://rabbit/?heartbeat=5", Want: "amqp://rabbit/root__feat_x?heartbeat=5"},
			}},
		{"bitnami", "bitnamilegacy/rabbitmq:4.1.3",
			[]string{"RABBITMQ_VHOST=app", "RABBITMQ_USERNAME=app", "RABBITMQ_PASSWORD=pw"},
			[]datastoretest.Rewrite{
				{In: "amqp://app:pw@rabbit:5672/app", Want: "amqp://app:pw@rabbit:5672/app__feat_x"},
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			datastoretest.Run(t, datastoretest.Case{
				Engine: Engine{}, Image: c.image, Env: c.env, Port: port,
				Rewrites: c.rewrites, Seed: seed, Seen: seen,
			})
		})
	}
}

// markerDefs is a quorum queue bound to a fanout exchange, with a policy,
// in vhost v.
func markerDefs(v string) string {
	return fmt.Sprintf(`{
	"queues": [{"name": "marker", "vhost": %[1]q, "durable": true, "auto_delete": false, "arguments": {"x-queue-type": "quorum"}}],
	"exchanges": [{"name": "dx.marker", "vhost": %[1]q, "type": "fanout", "durable": true, "auto_delete": false, "internal": false, "arguments": {}}],
	"bindings": [{"source": "dx.marker", "vhost": %[1]q, "destination": "marker", "destination_type": "queue", "routing_key": "", "arguments": {}}],
	"policies": [{"name": "limit", "vhost": %[1]q, "pattern": "^marker$", "apply-to": "queues", "definition": {"delivery-limit": 5}, "priority": 0}]
}`, v)
}

// publish sends one message to dx.marker in $V: with rabbitmqadmin (2.x)
// where the image has it, else the management API with curl (bitnami).
const publish = `if command -v rabbitmqadmin >/dev/null; then
	rabbitmqadmin -u "$U" -p "$P" -V "$V" publish message --exchange dx.marker --routing-key "" --payload hi
else
	curl -sf -u "$U:$P" -H 'content-type: application/json' \
		-d '{"properties":{},"routing_key":"","payload":"hi","payload_encoding":"string"}' \
		"http://localhost:15672/api/exchanges/$VE/dx.marker/publish"
fi`

// seed declares the marker layout in ref and publishes a message to it.
func seed(ctx context.Context, s datastore.Server, ref string) error {
	if err := (admin{s: s}).importDefs(ctx, []byte(markerDefs(ref))); err != nil {
		return err
	}
	ve := ref
	if ref == defaultVhost {
		ve = "%2F"
	}
	_, err := s.Exec(ctx, []string{"sh", "-c", publish}, "U="+s.User, "P="+s.Password, "V="+ref, "VE="+ve)
	return err
}

// seen reports whether ref's marker queue holds a message. Every store it
// is asked about was made after seed, so the queue (a quorum queue) and
// its binding must be there: a fresh store holds the layout.
func seen(ctx context.Context, s datastore.Server, ref string) (bool, error) {
	a := admin{s: s}
	out, err := a.ctl(ctx, "list_bindings", "-p", ref, "source_name", "destination_name", "--formatter", "json")
	if err != nil {
		return false, err
	}
	var bs []binding
	if err := json.Unmarshal([]byte(out), &bs); err != nil {
		return false, err
	}
	if !slices.Contains(bs, binding{"dx.marker", "marker"}) {
		return false, fmt.Errorf("vhost %s has no binding dx.marker -> marker: %s", ref, out)
	}
	for range 10 {
		out, err := a.ctl(ctx, "list_queues", "-p", ref, "name", "messages", "type", "--formatter", "json")
		if err != nil {
			return false, err
		}
		var qs []queue
		if err := json.Unmarshal([]byte(out), &qs); err != nil {
			return false, err
		}
		i := slices.IndexFunc(qs, func(q queue) bool { return q.Name == "marker" })
		if i < 0 {
			return false, fmt.Errorf("vhost %s has no queue marker: %s", ref, out)
		}
		if qs[i].Type != "quorum" {
			return false, fmt.Errorf("vhost %s's marker is %s, not quorum", ref, qs[i].Type)
		}
		if qs[i].Messages > 0 {
			return true, nil
		}
		time.Sleep(500 * time.Millisecond) // a quorum queue's count lags a publish
	}
	return false, nil
}

// binding and queue are rows of list_bindings and list_queues.
type (
	binding struct {
		Source      string `json:"source_name"`
		Destination string `json:"destination_name"`
	}
	queue struct {
		Name     string `json:"name"`
		Type     string `json:"type"`
		Messages int    `json:"messages"`
	}
)

func TestEngine_OverlayName_DefaultVhostIsRoot(t *testing.T) {
	t.Parallel()
	tests := []struct{ base, inst, want string }{
		{"app", "feat/x", "app__feat_x"},
		{"/", "feat/x", "root__feat_x"},
		{"My App", "Feat-X", "My App__feat_x"},
	}
	for _, tt := range tests {
		if got := (Engine{}).OverlayName(tt.base, tt.inst); got != tt.want {
			t.Errorf("OverlayName(%q, %q) = %q, want %q", tt.base, tt.inst, got, tt.want)
		}
	}
}

func TestEngine_Owns_ExactForDefaultVhost(t *testing.T) {
	t.Parallel()
	tests := []struct {
		base, name string
		want       bool
	}{
		{"/", "root__feat_x", true},
		{"/", "/__feat_x", false},
		{"/", "root", false},
		{"/", "/", false},
		{"/", "app__feat_x", false},
		{"app", "app__feat_x", true},
		{"app", "root__feat_x", false},
		{"app", "app__Feat_x", false},
		{"app", "app__x_kept_1", false},
	}
	for _, tt := range tests {
		if got := (Engine{}).Owns(tt.base, tt.name); got != tt.want {
			t.Errorf("Owns(%q, %q) = %v, want %v", tt.base, tt.name, got, tt.want)
		}
	}
}

func TestEngine_Rewrite_VhostPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		value, from, to, want string
		ok                    bool
	}{
		{"amqp://u:p@h:5672/app", "app", "app__x", "amqp://u:p@h:5672/app__x", true},
		{"AMQPS://h/app?heartbeat=10", "app", "app__x", "amqps://h/app__x?heartbeat=10", true},
		{"amqp://h/%2F", "/", "root__x", "amqp://h/root__x", true},
		{"amqp://h", "/", "root__x", "amqp://h/root__x", true},
		{"amqp://h/", "/", "root__x", "amqp://h/root__x", true},
		{"amqp://h/root__x", "root__x", "/", "amqp://h/%2F", true},
		{"amqp://h/a%2Fb", "a/b", "a/b__x", "amqp://h/a%2Fb__x", true},
		{"amqp://h/my%20app", "my app", "my app__x", "amqp://h/my%20app__x", true},
		{"amqp://h/other", "app", "app__x", "amqp://h/other", false},
		{"amqp://h/app", "/", "root__x", "amqp://h/app", false},
		{"redis://h/app", "app", "app__x", "redis://h/app", false},
		{"https://h/app", "app", "app__x", "https://h/app", false},
		{"app", "app", "app__x", "app", false},
	}
	for _, tt := range tests {
		got, ok := Engine{}.Rewrite(tt.value, tt.from, tt.to)
		if got != tt.want || ok != tt.ok {
			t.Errorf("Rewrite(%q, %q, %q) = %q, %v; want %q, %v", tt.value, tt.from, tt.to, got, ok, tt.want, tt.ok)
		}
	}
}

func TestEngine_Defaults_OfficialBitnamiAndNone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  map[string]string
		want datastore.Config
	}{
		{"none", nil, datastore.Config{Name: "/", User: "guest", Password: "guest"}},
		{"official", map[string]string{"RABBITMQ_DEFAULT_VHOST": "app", "RABBITMQ_DEFAULT_USER": "u", "RABBITMQ_DEFAULT_PASS": "p"},
			datastore.Config{Name: "app", User: "u", Password: "p"}},
		{"bitnami", map[string]string{"RABBITMQ_VHOST": "app", "RABBITMQ_USERNAME": "u", "RABBITMQ_PASSWORD": "p"},
			datastore.Config{Name: "app", User: "u", Password: "p"}},
	}
	for _, tt := range tests {
		got := Engine{}.Defaults(func(k string) string { return tt.env[k] }, func(string) string { return "" })
		if got.Name != tt.want.Name || got.User != tt.want.User || got.Password != tt.want.Password {
			t.Errorf("%s: Defaults = %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

func TestEngine_HostEnv_EscapesVhost(t *testing.T) {
	t.Parallel()
	c := datastore.Config{User: "app", Password: "pw"}
	tests := []struct{ ref, want string }{
		{"app__x", "AMQP_URL=amqp://app:pw@localhost:15672/app__x"},
		{"/", "AMQP_URL=amqp://app:pw@localhost:15672/%2F"},
	}
	for _, tt := range tests {
		if got := (Engine{}).HostEnv(c, 15672, tt.ref); !slices.Equal(got, []string{tt.want}) {
			t.Errorf("HostEnv(%q) = %v, want %s", tt.ref, got, tt.want)
		}
	}
}

func TestForVhost_KeepsBaseLayout_MovesIt(t *testing.T) {
	t.Parallel()
	in := definitions{
		"queues": json.RawMessage(`[{"name":"q","vhost":"app","durable":true,"arguments":{"x-queue-type":"quorum"},"type":"quorum"},
			{"name":"other","vhost":"else"}]`),
		"permissions": json.RawMessage(`[{"user":"app","vhost":"app","configure":".*","write":".*","read":"^r"},
			{"user":"x","vhost":"else","configure":"","write":"","read":""}]`),
		"parameters": json.RawMessage(`[{"component":"shovel","name":"s","vhost":"app","value":{}}]`),
		"users":      json.RawMessage(`[{"name":"app"}]`),
	}
	out, users, err := forVhost(in, "app", "app__x")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(users, []string{"app"}) {
		t.Errorf("users = %v", users)
	}
	for _, k := range []string{"parameters", "users", "exchanges"} {
		if _, ok := out[k]; ok {
			t.Errorf("carried %s", k)
		}
	}
	var qs []map[string]any
	if err := json.Unmarshal(out["queues"], &qs); err != nil {
		t.Fatal(err)
	}
	if len(qs) != 1 || qs[0]["vhost"] != "app__x" || qs[0]["type"] != "quorum" ||
		qs[0]["arguments"].(map[string]any)["x-queue-type"] != "quorum" {
		t.Errorf("queues = %v", qs)
	}
	var ps []map[string]any
	if err := json.Unmarshal(out["permissions"], &ps); err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[0]["vhost"] != "app__x" || ps[0]["read"] != "^r" {
		t.Errorf("permissions = %v", ps)
	}
}
