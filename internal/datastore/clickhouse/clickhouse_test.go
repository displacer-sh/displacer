package clickhouse

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/datastoretest"
)

func TestEngine_Conformance(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		image string
		env   []string
		port  int
		rw    []datastoretest.Rewrite
	}{
		{
			name:  "named database",
			image: "clickhouse/clickhouse-server:25.8-alpine",
			env:   []string{"CLICKHOUSE_DB=app", "CLICKHOUSE_USER=app", "CLICKHOUSE_PASSWORD=pw"},
			port:  8123,
			rw: []datastoretest.Rewrite{
				{In: "clickhouse://app:pw@db:9000/app", Want: "clickhouse://app:pw@db:9000/app__feat_x"},
				{In: "tcp://db:9000/app?secure=false", Want: "tcp://db:9000/app__feat_x?secure=false"},
				{In: "http://app:pw@db:8123/?database=app", Want: "http://app:pw@db:8123/?database=app__feat_x"},
			},
		},
		{
			name:  "default database",
			image: "clickhouse:25.8",
			port:  9000,
			rw: []datastoretest.Rewrite{
				{In: "clickhouse://db:9000/default", Want: "clickhouse://db:9000/default__feat_x"},
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			datastoretest.Run(t, datastoretest.Case{
				Engine:   Engine{},
				Image:    c.image,
				Env:      c.env,
				Port:     c.port,
				Rewrites: c.rw,
				Seed:     seed,
				Seen:     seen,
			})
		})
	}
}

// seed makes a table with a row, a view over it, and a materialized view
// into a second table, so a copy has all three kinds to carry.
func seed(ctx context.Context, s datastore.Server, name string) error {
	a := Engine{}.Admin(s).(admin)
	db := quote(name)
	for _, q := range []string{
		"CREATE DATABASE IF NOT EXISTS " + db,
		"CREATE TABLE " + db + ".marker (n UInt32) ENGINE = MergeTree ORDER BY n",
		"CREATE TABLE " + db + ".totals (n UInt32) ENGINE = MergeTree ORDER BY n",
		"CREATE VIEW " + db + ".v_marker AS SELECT n FROM " + db + ".marker",
		"CREATE VIEW " + db + ".v_over_view AS SELECT n FROM " + quote(name) + ".v_marker",
		"CREATE MATERIALIZED VIEW " + db + ".mv_totals TO " + db + ".totals AS SELECT n FROM " + db + ".marker",
		"INSERT INTO " + db + ".marker VALUES (1)",
	} {
		if _, err := a.run(ctx, "", q); err != nil {
			return err
		}
	}
	return nil
}

// seen reports whether the table, both views and the materialized view's
// target all hold what seed put there. A view that read the base would
// still see its row, so it also checks a view names its own database.
func seen(ctx context.Context, s datastore.Server, name string) (bool, error) {
	a := Engine{}.Admin(s).(admin)
	out, err := a.run(ctx, "", "SELECT count() FROM system.tables WHERE database = {db:String} AND name = 'marker'", "db", name)
	if err != nil || out != "1" {
		return false, err
	}
	for _, q := range []string{"marker", "v_marker", "v_over_view", "totals"} {
		out, err := a.run(ctx, "", "SELECT count() FROM "+quote(name)+"."+quote(q))
		if err != nil {
			return false, err
		}
		if out != "1" {
			return false, nil
		}
	}
	out, err = a.run(ctx, "", "SELECT count() FROM system.tables WHERE database = {db:String} AND engine IN ('View', 'MaterializedView') AND position(create_table_query, {db:String}) > 0 AND position(create_table_query, {other:String}) = 0", "db", name, "other", otherDB(s, name)+".")
	return out == "3", err
}

// otherDB is a database name that must not appear in name's views.
func otherDB(s datastore.Server, name string) string {
	if name == s.Name {
		return "never_there"
	}
	return s.Name
}

func TestEngine_Defaults_Table(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  map[string]string
		want datastore.Config
	}{
		{"bare image", nil, datastore.Config{Name: "default", User: "default"}},
		{"set", map[string]string{"CLICKHOUSE_DB": "app", "CLICKHOUSE_USER": "u", "CLICKHOUSE_PASSWORD": "p"},
			datastore.Config{Name: "app", User: "u", Password: "p"}},
		{"bitnami", map[string]string{"CLICKHOUSE_ADMIN_USER": "root", "CLICKHOUSE_ADMIN_PASSWORD": "p"},
			datastore.Config{Name: "default", User: "root", Password: "p"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := (Engine{}).Defaults(func(k string) string { return tt.env[k] }, nil); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Defaults = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestEngine_Owns_SystemAndDefault_False(t *testing.T) {
	t.Parallel()
	e := Engine{}
	for _, base := range []string{"app", "default"} {
		if n := e.OverlayName(base, "x"); !e.Owns(base, n) {
			t.Errorf("Owns(%q, %q) = false", base, n)
		}
	}
	for _, name := range []string{"default", "system", "information_schema", "INFORMATION_SCHEMA", "system__x", "app__x_kept_1"} {
		if e.Owns("app", name) {
			t.Errorf("Owns claims %q", name)
		}
	}
}

func TestEngine_Rewrite_Table(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"clickhouse://u:p@db:9000/app", "clickhouse://u:p@db:9000/app__x", true},
		{"tcp://db:9000/app?secure=true", "tcp://db:9000/app__x?secure=true", true},
		{"clickhouse://db:9000/other", "", false},
		{"http://db:8123/?database=app&user=u", "http://db:8123/?database=app__x&user=u", true},
		{"https://db:8443/?database=app", "https://db:8443/?database=app__x", true},
		{"http://db:8123/?database=other", "", false},
		{"https://example.com/app", "", false},
		{"https://example.com/?database=app", "", false},
		{"http://db:8123/app", "", false},
		{"postgres://db/app", "", false},
	}
	for _, tt := range tests {
		got, ok := Engine{}.Rewrite(tt.in, "app", "app__x")
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("Rewrite(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestRewriteDB_Table(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, in, want string }{
		{"bare", "CREATE VIEW app.v AS SELECT a FROM app.t", "CREATE VIEW `new`.v AS SELECT a FROM `new`.t"},
		{"quoted", "CREATE VIEW `app`.`v` AS SELECT 1 FROM \"app\".t", "CREATE VIEW `new`.`v` AS SELECT 1 FROM `new`.t"},
		{"string literal", "SELECT 'app.x' FROM app.t WHERE s = 'it''s app.y'", "SELECT 'app.x' FROM `new`.t WHERE s = 'it''s app.y'"},
		{"column after dot", "SELECT t.app.b, app FROM app.t", "SELECT t.app.b, app FROM `new`.t"},
		{"longer name", "SELECT 1 FROM app2.t, myapp.t", "SELECT 1 FROM app2.t, myapp.t"},
		{"no dot", "SELECT app FROM t", "SELECT app FROM t"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := rewriteDB(tt.in, "app", "new"); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("rewriteDB(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestInfo_Images_Table(t *testing.T) {
	t.Parallel()
	for _, img := range []string{"clickhouse/clickhouse-server", "clickhouse", "bitnami/clickhouse"} {
		if !slices.Contains(Engine{}.Info().Images, img) {
			t.Errorf("Images lacks %s", img)
		}
	}
}

func TestEngine_HostEnv_Table(t *testing.T) {
	t.Parallel()
	c := datastore.Config{User: "app", Password: "p w"}
	tests := []struct {
		name string
		c    datastore.Config
		port int
		ref  string
		want string
	}{
		{"http", c, 8123, "app__x", "CLICKHOUSE_URL=http://app:p%20w@localhost:8123/?database=app__x"},
		{"https", c, 8443, "app", "CLICKHOUSE_URL=https://app:p%20w@localhost:8443/?database=app"},
		{"native", c, 9000, "app__x", "CLICKHOUSE_URL=clickhouse://app:p%20w@localhost:9000/app__x"},
		{"no password", datastore.Config{User: "default"}, 8123, "default", "CLICKHOUSE_URL=http://default@localhost:8123/?database=default"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Engine{}.HostEnv(tt.c, tt.port, tt.ref)
			if len(got) != 1 || got[0] != tt.want {
				t.Errorf("HostEnv = %q, want %q", got, tt.want)
			}
		})
	}
}
