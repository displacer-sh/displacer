package mysql

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/datastoretest"
)

var mysqlRewrites = []datastoretest.Rewrite{
	{In: "mysql://app:pw@db:3306/app", Want: "mysql://app:pw@db:3306/app__feat_x"},
	{In: "mysql://app@db:3306/app?ssl-mode=DISABLED", Want: "mysql://app@db:3306/app__feat_x?ssl-mode=DISABLED"},
	{In: "mysql2://app:pw@db/app", Want: "mysql2://app:pw@db/app__feat_x"},
	{In: "mysql+pymysql://app:pw@db:3306/app?charset=utf8mb4", Want: "mysql+pymysql://app:pw@db:3306/app__feat_x?charset=utf8mb4"},
	{In: "mariadb://app:pw@db:3306/app", Want: "mariadb://app:pw@db:3306/app__feat_x"},
	{In: "jdbc:mysql://db:3306/app?useSSL=false", Want: "jdbc:mysql://db:3306/app__feat_x?useSSL=false"},
	{In: "jdbc:mariadb://db:3306/app", Want: "jdbc:mariadb://db:3306/app__feat_x"},
}

// seed and seen use a marker table, as the suite asks. The ref is the
// database name.
func seed(ctx context.Context, s datastore.Server, ref string) error {
	a, l, err := open(ctx, s)
	if err != nil {
		return err
	}
	_, err = a.run(ctx, l, ref, "CREATE TABLE marker (n int); INSERT INTO marker VALUES (1)")
	return err
}

func seen(ctx context.Context, s datastore.Server, ref string) (bool, error) {
	a, l, err := open(ctx, s)
	if err != nil {
		return false, err
	}
	out, err := a.run(ctx, l, "", "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = "+lit(ref)+" AND table_name = 'marker'")
	return out == "1", err
}

func open(ctx context.Context, s datastore.Server) (*admin, login, error) {
	a := &admin{s: s}
	l, err := a.use(ctx)
	return a, l, err
}

func conformance(t *testing.T, e datastore.Engine, image string, env ...string) {
	t.Helper()
	t.Parallel()
	datastoretest.Run(t, datastoretest.Case{
		Engine: e, Image: image, Env: env, Port: 3306,
		Rewrites: mysqlRewrites, Seed: seed, Seen: seen,
	})
}

func TestEngine_Conformance(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		e     datastore.Engine
		image string
		env   []string
	}{
		{"mysql 8.4 with root", Engine{}, "mysql:8.4", []string{"MYSQL_DATABASE=app", "MYSQL_ROOT_PASSWORD=pw"}},
		{"mysql 8.4 with app user", Engine{}, "mysql:8.4", []string{"MYSQL_DATABASE=app", "MYSQL_USER=app", "MYSQL_PASSWORD=apppw", "MYSQL_ROOT_PASSWORD=pw"}},
		{"mysql 8.0 with root", Engine{}, "mysql:8.0", []string{"MYSQL_DATABASE=app", "MYSQL_ROOT_PASSWORD=pw"}},
		{"percona", Engine{}, "percona/percona-server:8.4", []string{"MYSQL_DATABASE=app", "MYSQL_USER=app", "MYSQL_PASSWORD=apppw", "MYSQL_ROOT_PASSWORD=pw"}},
		{"bitnami mysql", Engine{}, "bitnamilegacy/mysql:8.4", []string{"MYSQL_DATABASE=app", "MYSQL_USER=app", "MYSQL_PASSWORD=apppw", "MYSQL_ROOT_PASSWORD=pw"}},
		{"mariadb 11 with root", MariaDB{}, "mariadb:11.4", []string{"MARIADB_DATABASE=app", "MARIADB_ROOT_PASSWORD=pw"}},
		{"mariadb 11 with app user", MariaDB{}, "mariadb:11.4", []string{"MARIADB_DATABASE=app", "MARIADB_USER=app", "MARIADB_PASSWORD=apppw", "MARIADB_ROOT_PASSWORD=pw"}},
		{"mariadb 10 with mysql variables", MariaDB{}, "mariadb:10.11", []string{"MYSQL_DATABASE=app", "MYSQL_USER=app", "MYSQL_PASSWORD=apppw", "MYSQL_ROOT_PASSWORD=pw"}},
		{"mariadb empty root password", MariaDB{}, "mariadb:11.4", []string{"MARIADB_DATABASE=app", "MARIADB_ALLOW_EMPTY_ROOT_PASSWORD=1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { conformance(t, tt.e, tt.image, tt.env...) })
	}
}

func TestDefaults_Variables_ReadAsTheImageDoes(t *testing.T) {
	t.Parallel()
	env := func(m map[string]string) datastore.Env { return func(k string) string { return m[k] } }
	tests := []struct {
		name string
		e    datastore.Engine
		env  map[string]string
		want datastore.Config
	}{
		{"mysql app user", Engine{}, map[string]string{"MYSQL_DATABASE": "d", "MYSQL_USER": "u", "MYSQL_PASSWORD": "p", "MYSQL_ROOT_PASSWORD": "r"}, datastore.Config{Name: "d", User: "u", Password: "p"}},
		{"mysql root only", Engine{}, map[string]string{"MYSQL_DATABASE": "d", "MYSQL_ROOT_PASSWORD": "r"}, datastore.Config{Name: "d", User: "root", Password: "r"}},
		{"mariadb own variables first", MariaDB{}, map[string]string{"MARIADB_DATABASE": "m", "MYSQL_DATABASE": "d", "MARIADB_USER": "u", "MARIADB_PASSWORD": "p"}, datastore.Config{Name: "m", User: "u", Password: "p"}},
		{"mariadb falls back to mysql", MariaDB{}, map[string]string{"MYSQL_DATABASE": "d", "MYSQL_USER": "u", "MYSQL_PASSWORD": "p"}, datastore.Config{Name: "d", User: "u", Password: "p"}},
		{"mariadb root", MariaDB{}, map[string]string{"MARIADB_DATABASE": "d", "MARIADB_ROOT_PASSWORD": "r"}, datastore.Config{Name: "d", User: "root", Password: "r"}},
		{"mysql ignores mariadb variables", Engine{}, map[string]string{"MARIADB_DATABASE": "d"}, datastore.Config{User: "root"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.e.Defaults(env(tt.env), env(nil)); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Defaults = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestOverlayName_Long_FitsSixtyFour(t *testing.T) {
	t.Parallel()
	n := Engine{}.OverlayName("app", strings.Repeat("x", 100))
	if len(n) > maxName || !(Engine{}).Owns("app", n) {
		t.Errorf("OverlayName = %q (%d bytes)", n, len(n))
	}
}

func TestOwns_Names_OnlyWorktreeDatabases(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		want bool
	}{
		{"app__feat_x", true},
		{"app", false},
		{"mysql", false},
		{"sys", false},
		{"app__", false},
		{"app__feat_kept_1", false},
		{"other__feat", false},
	}
	for _, tt := range tests {
		if got := (Engine{}).Owns("app", tt.name); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Owns(app, %q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestRewrite_Forms_PointAtTheWorktree(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"mysql://u:p@db:3306/app", "mysql://u:p@db:3306/wt"},
		{"mysql2://u@db/app?x=1", "mysql2://u@db/wt?x=1"},
		{"mariadb+pymysql://u:p@db/app", "mariadb+pymysql://u:p@db/wt"},
		{"jdbc:mysql://db:3306/app?useSSL=false", "jdbc:mysql://db:3306/wt?useSSL=false"},
		{"JDBC:MariaDB://db/app", "JDBC:mariadb://db/wt"},
	}
	for _, tt := range tests {
		got, ok := Engine{}.Rewrite(tt.in, "app", "wt")
		if !ok || !strings.EqualFold(got, tt.want) {
			t.Errorf("Rewrite(%q) = %q, %v; want %q", tt.in, got, ok, tt.want)
		}
	}
	for _, in := range []string{"mysql://u@db/other", "postgres://u@db/app", "jdbc:postgresql://db/app", "db", "jdbc:mysql:"} {
		if got, ok := (Engine{}).Rewrite(in, "app", "wt"); ok {
			t.Errorf("Rewrite(%q) = %q, true; want untouched", in, got)
		}
	}
}

func TestQuote_Hostile_Escaped(t *testing.T) {
	t.Parallel()
	if got := ident("a`b"); got != "`a``b`" {
		t.Errorf("ident = %s", got)
	}
	if got := lit(`a'b\`); got != `'a''b\\'` {
		t.Errorf("lit = %s", got)
	}
}

func TestHostEnv_Config_MySQLURL(t *testing.T) {
	t.Parallel()
	c := datastore.Config{Name: "app", User: "app", Password: "pw"}
	want := []string{"DATABASE_URL=mysql://app:pw@localhost:13306/app__feat_x"}
	for _, e := range []datastore.Engine{Engine{}, MariaDB{}} {
		if got := e.HostEnv(c, 13306, "app__feat_x"); !slices.Equal(got, want) {
			t.Errorf("%s HostEnv = %v, want %v", e.Info().Name, got, want)
		}
	}
}
