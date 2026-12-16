package redis

import (
	"context"
	"testing"
	"time"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/datastoretest"
)

var rewrites = []datastoretest.Rewrite{
	{In: "redis://:pw@cache:6379/0", Want: "redis://:pw@cache:6379/7"},
	{In: "rediss://cache:6379/0?timeout=1s", Want: "rediss://cache:6379/7?timeout=1s"},
	{In: "valkey://cache:6379", Want: "valkey://cache:6379/7"},
	{In: "redis://cache:6379?db=0", Want: "redis://cache:6379?db=7"},
}

func conformance(t *testing.T, e Engine, cli, image string, env, cmd []string) {
	t.Helper()
	t.Parallel()
	run := func(ctx context.Context, s datastore.Server, ref string, args ...string) (string, error) {
		full := append([]string{cli, "-e", "-n", ref}, args...)
		var e []string
		if s.Password != "" {
			e = []string{"REDISCLI_AUTH=" + s.Password}
		}
		return s.Exec(ctx, full, e...)
	}
	datastoretest.Run(t, datastoretest.Case{
		Engine: e, Image: image, Env: env, Cmd: cmd, Port: 6379,
		Rewrites: rewrites, RewriteTo: "7",
		Ready: 3 * time.Minute,
		Seed: func(ctx context.Context, s datastore.Server, ref string) error {
			_, err := run(ctx, s, ref, "SET", "marker", "1")
			return err
		},
		Seen: func(ctx context.Context, s datastore.Server, ref string) (bool, error) {
			out, err := run(ctx, s, ref, "EXISTS", "marker")
			return out == "1", err
		},
	})
}

func TestRedis_Conformance(t *testing.T) {
	conformance(t, Redis(), "redis-cli", "redis:8.2-alpine", []string{"REDIS_PASSWORD=pw"}, []string{"redis-server", "--requirepass", "pw"})
}

func TestRedis_ConformanceNoPassword(t *testing.T) {
	conformance(t, Redis(), "redis-cli", "redis:8.2-alpine", nil, nil)
}

func TestRedis_ConformanceBitnami(t *testing.T) {
	conformance(t, Redis(), "redis-cli", "bitnami/redis:latest", []string{"REDIS_PASSWORD=pw"}, nil)
}

func TestRedis_ConformanceStack(t *testing.T) {
	conformance(t, Redis(), "redis-cli", "redis/redis-stack-server:7.4.0-v3", nil, nil)
}

func TestValkey_Conformance(t *testing.T) {
	conformance(t, Valkey(), "valkey-cli", "valkey/valkey:9.0", nil, nil)
}

func TestKeyDB_Conformance(t *testing.T) {
	conformance(t, KeyDB(), "keydb-cli", "eqalpha/keydb:latest", nil, nil)
}

func TestEngine_Rewrite_Table(t *testing.T) {
	t.Parallel()
	e := Redis()
	tests := []struct {
		name, in, from, to, want string
		ok                       bool
	}{
		{"path", "redis://c:6379/0", "0", "3", "redis://c:6379/3", true},
		{"no path is 0", "redis://c:6379", "0", "3", "redis://c:6379/3", true},
		{"base 2", "rediss://c/2", "2", "5", "rediss://c/5", true},
		{"other db", "redis://c/1", "0", "3", "redis://c/1", false},
		{"db param", "redis://c?db=0", "0", "3", "redis://c?db=3", true},
		{"db param other", "redis://c?db=1", "0", "3", "redis://c?db=1", false},
		{"http", "http://c/0", "0", "3", "http://c/0", false},
		{"already", "redis://c/3", "0", "3", "redis://c/3", false},
		{"not a number", "redis://c/0", "0", "0__x", "redis://c/0", false},
		{"not a url", "cache", "0", "3", "cache", false},
	}
	for _, tc := range tests {
		got, ok := e.Rewrite(tc.in, tc.from, tc.to)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: Rewrite(%q) = %q, %v; want %q, %v", tc.name, tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestEngine_Names_Joined(t *testing.T) {
	t.Parallel()
	e := Valkey()
	if n := e.OverlayName("0", "feat-x"); n != "0__feat_x" {
		t.Errorf("OverlayName = %q", n)
	}
	for _, n := range []string{"0", "3", "0__", "0__Feat", "1__x", "0__x_kept_1", "pending:0__x"} {
		if e.Owns("0", n) {
			t.Errorf("Owns claims %q", n)
		}
	}
}

func TestEngine_Defaults_Password(t *testing.T) {
	t.Parallel()
	env := func(m map[string]string) datastore.Env { return func(k string) string { return m[k] } }
	tests := []struct {
		name           string
		e              Engine
		server, client map[string]string
		db, pw         string
	}{
		{"server", Valkey(), map[string]string{"VALKEY_PASSWORD": "v", "REDIS_DB": "2"}, nil, "2", "v"},
		{"client", Redis(), nil, map[string]string{"REDIS_PASSWORD": "c", "REDIS_DB": "3"}, "3", "c"},
		{"server first", Redis(), map[string]string{"REDIS_PASSWORD": "s"}, map[string]string{"REDIS_PASSWORD": "c"}, "0", "s"},
		{"bad db", KeyDB(), nil, map[string]string{"REDIS_DB": "x"}, "0", ""},
	}
	for _, tc := range tests {
		c := tc.e.Defaults(env(tc.server), env(tc.client))
		if c.Name != tc.db || c.Password != tc.pw {
			t.Errorf("%s: Defaults = %+v", tc.name, c)
		}
	}
}

func TestEngine_HostEnv_Flavor(t *testing.T) {
	t.Parallel()
	got := Valkey().HostEnv(datastore.Config{Password: "p"}, 7000, "3")
	want := []string{"REDIS_URL=redis://:p@localhost:7000/3", "VALKEY_URL=redis://:p@localhost:7000/3"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("HostEnv = %v, want %v", got, want)
	}
}
