package pgadmin

import (
	"context"
	"strings"
	"testing"
)

func TestOverlayName_Instances_SafeAndBounded(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 80)
	tests := []struct{ base, inst, want string }{
		{"app", "feat-login", "app__feat_login"},
		{"app__1a2b3c4d5e6f", "Feat/X", "app__1a2b3c4d5e6f__feat_x"},
	}
	for _, tt := range tests {
		if got := OverlayName(tt.base, tt.inst); got != tt.want {
			t.Errorf("OverlayName(%q, %q) = %q, want %q", tt.base, tt.inst, got, tt.want)
		}
	}
	a, b := OverlayName("app", long+"a"), OverlayName("app", long+"b")
	if len(a) != MaxIdent || a == b || !strings.HasPrefix(a, "app__") {
		t.Errorf("long names: %q %q", a, b)
	}
}

func TestCreateSQL_Versions_FileCopyFrom15(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, tmpl string
		version    int
		want       string
	}{
		{"fresh", "", 180000, `CREATE DATABASE "d" OWNER "r"`},
		{"copy on 18", "t", 180000, `CREATE DATABASE "d" OWNER "r" TEMPLATE "t" STRATEGY FILE_COPY`},
		{"copy on 14", "t", 140000, `CREATE DATABASE "d" OWNER "r" TEMPLATE "t"`},
	}
	for _, tt := range tests {
		if got := CreateSQL("d", "r", tt.tmpl, tt.version); got != tt.want {
			t.Errorf("%s: %s, want %s", tt.name, got, tt.want)
		}
	}
}

func TestPsql_Host_ConnectsOverTCPWithPassword(t *testing.T) {
	t.Parallel()
	var gotEnv []string
	var gotCmd []string
	s := Server{User: "postgres", Password: "pw", Host: "127.0.0.1",
		Exec: func(_ context.Context, cmd []string, env ...string) (string, error) {
			gotCmd, gotEnv = cmd, env
			return "1", nil
		}}
	if ok, err := s.Exists(context.Background(), "it's"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if strings.Join(gotEnv, " ") != "PGPASSWORD=pw PGHOST=127.0.0.1" {
		t.Errorf("env = %v", gotEnv)
	}
	if last := gotCmd[len(gotCmd)-1]; last != "SELECT 1 FROM pg_database WHERE datname = 'it''s'" {
		t.Errorf("sql = %s", last)
	}
}
