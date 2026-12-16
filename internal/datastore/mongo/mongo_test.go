package mongo

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/datastoretest"
)

var rewrites = []datastoretest.Rewrite{
	{In: "mongodb://app:pw@db:27017/app?authSource=admin", Want: "mongodb://app:pw@db:27017/app__feat_x?authSource=admin"},
	{In: "mongodb://db:27017/app", Want: "mongodb://db:27017/app__feat_x"},
	{In: "mongodb+srv://app:pw@cluster.example.net/app?retryWrites=true", Want: "mongodb+srv://app:pw@cluster.example.net/app__feat_x?retryWrites=true"},
	{In: "mongodb://h1:27017,h2:27017,h3:27017/app?replicaSet=rs0&authSource=admin", Want: "mongodb://h1:27017,h2:27017,h3:27017/app__feat_x?replicaSet=rs0&authSource=admin"},
}

func conformance(t *testing.T, image string, env []string) {
	t.Helper()
	datastoretest.Run(t, datastoretest.Case{
		Engine:   Engine{},
		Image:    image,
		Env:      env,
		Port:     27017,
		Rewrites: rewrites,
		Seed: func(ctx context.Context, s datastore.Server, ref string) error {
			_, err := admin{s: s}.eval(ctx, `db.getSiblingDB(`+quote(ref)+`).marker.insertOne({n: 1})`)
			return err
		},
		Seen: func(ctx context.Context, s datastore.Server, ref string) (bool, error) {
			out, err := admin{s: s}.eval(ctx, `print(db.getSiblingDB(`+quote(ref)+`).marker.countDocuments({n: 1}))`)
			return out == "1", err
		},
	})
}

func TestEngine_Conformance_Mongo(t *testing.T) {
	t.Parallel()
	conformance(t, "mongo:8.0", []string{"MONGO_INITDB_ROOT_USERNAME=app", "MONGO_INITDB_ROOT_PASSWORD=pw", "MONGO_INITDB_DATABASE=app"})
}

func TestEngine_Conformance_MongoNoAuth(t *testing.T) {
	t.Parallel()
	conformance(t, "mongo:6.0", []string{"MONGO_INITDB_DATABASE=app"})
}

func TestEngine_Conformance_CommunityServer(t *testing.T) {
	t.Parallel()
	conformance(t, "mongodb/mongodb-community-server:8.0-ubi9", []string{
		"MONGODB_INITDB_ROOT_USERNAME=app", "MONGODB_INITDB_ROOT_PASSWORD=pw", "MONGODB_INITDB_DATABASE=app"})
}

// The 4.4 image has the old mongo shell and no mongosh.
func TestEngine_Conformance_OldShell(t *testing.T) {
	t.Parallel()
	conformance(t, "mongo:4.4", []string{"MONGO_INITDB_ROOT_USERNAME=app", "MONGO_INITDB_ROOT_PASSWORD=pw", "MONGO_INITDB_DATABASE=app"})
}

func TestEngine_Defaults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		env     map[string]string
		clients map[string]string
		want    datastore.Config
	}{
		{"nothing", nil, nil, datastore.Config{Name: "test"}},
		{"official", map[string]string{"MONGO_INITDB_ROOT_USERNAME": "u", "MONGO_INITDB_ROOT_PASSWORD": "p", "MONGO_INITDB_DATABASE": "d"}, nil,
			datastore.Config{User: "u", Password: "p", Name: "d"}},
		{"community server", map[string]string{"MONGODB_INITDB_ROOT_USERNAME": "u", "MONGODB_INITDB_ROOT_PASSWORD": "p"}, nil,
			datastore.Config{User: "u", Password: "p", Name: "test"}},
		{"bitnami root", map[string]string{"MONGODB_ROOT_PASSWORD": "p", "MONGODB_DATABASE": "d"}, nil,
			datastore.Config{User: "root", Password: "p", Name: "d"}},
		{"client names it", nil, map[string]string{"DB_NAME": "c"}, datastore.Config{Name: "c"}},
		{"client order", nil, map[string]string{"DB_NAME": "c", "MONGO_DATABASE": "m"}, datastore.Config{Name: "m"}},
		{"server wins", map[string]string{"MONGO_INITDB_DATABASE": "d"}, map[string]string{"DB_NAME": "c"}, datastore.Config{Name: "d"}},
		{"bitnami named root", map[string]string{"MONGODB_ROOT_USER": "r", "MONGODB_ROOT_PASSWORD": "p"}, nil,
			datastore.Config{User: "r", Password: "p", Name: "test"}},
	}
	for _, tc := range tests {
		got := Engine{}.Defaults(func(k string) string { return tc.env[k] }, func(k string) string { return tc.clients[k] })
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: Defaults = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestEngine_Rewrite(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in, from, want string
		ok                   bool
	}{
		{"auth source stays", "mongodb://u:p@db:27017/app?authSource=admin", "app", "mongodb://u:p@db:27017/x?authSource=admin", true},
		{"no query", "mongodb://db/app", "app", "mongodb://db/x", true},
		{"srv", "mongodb+srv://u:p@c.example.net/app?retryWrites=true&w=majority", "app", "mongodb+srv://u:p@c.example.net/x?retryWrites=true&w=majority", true},
		{"hosts list", "mongodb://a:1,b:2/app?replicaSet=rs", "app", "mongodb://a:1,b:2/x?replicaSet=rs", true},
		{"encoded password", "mongodb://u:p%2Fq%3F@db/app", "app", "mongodb://u:p%2Fq%3F@db/x", true},
		{"upper scheme", "MONGODB://db/app", "app", "MONGODB://db/x", true},
		{"other database", "mongodb://db/other", "app", "mongodb://db/other", false},
		{"no database, base is test", "mongodb://db:27017", "test", "mongodb://db:27017/x", true},
		{"no database, query only", "mongodb://db:27017/?authSource=admin", "test", "mongodb://db:27017/x?authSource=admin", true},
		{"no database, base is app", "mongodb://db:27017/?authSource=admin", "app", "mongodb://db:27017/?authSource=admin", false},
		{"other scheme", "postgres://db/app", "app", "postgres://db/app", false},
		{"not a url", "app", "app", "app", false},
	}
	for _, tc := range tests {
		got, ok := Engine{}.Rewrite(tc.in, tc.from, "x")
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: Rewrite(%q) = %q, %v; want %q, %v", tc.name, tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestEngine_Owns_SystemAndForeign_Never(t *testing.T) {
	t.Parallel()
	e := Engine{}
	for _, n := range []string{"admin", "config", "local", "app", "app__", "app__-x", "other__x"} {
		if e.Owns("app", n) {
			t.Errorf("Owns(app, %q) = true", n)
		}
	}
	if n := e.OverlayName("app", "feat-x"); n != "app__feat_x" || !e.Owns("app", n) {
		t.Errorf("OverlayName = %q", n)
	}
	if n := e.OverlayName("app", strings.Repeat("x", 100)); len(n) > maxName {
		t.Errorf("OverlayName is %d bytes", len(n))
	}
}

func TestEngine_HostEnv_Root_AuthSource(t *testing.T) {
	t.Parallel()
	got := Engine{}.HostEnv(datastore.Config{User: "u", Password: "p@x"}, 27017, "app")
	if len(got) != 1 || got[0] != "MONGODB_URI=mongodb://u:p%40x@localhost:27017/app?authSource=admin" {
		t.Errorf("HostEnv = %q", got)
	}
	got = Engine{}.HostEnv(datastore.Config{}, 27017, "app")
	if len(got) != 1 || got[0] != "MONGODB_URI=mongodb://localhost:27017/app" {
		t.Errorf("HostEnv without auth = %q", got)
	}
}
