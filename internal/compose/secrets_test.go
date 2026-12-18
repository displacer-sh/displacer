package compose

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoad_FileSecrets_MountedReadOnly(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, ref, target string
	}{
		{"short", "[db_pw]", "/run/secrets/db_pw"},
		{"relative target", "[{source: db_pw, target: pw}]", "/run/secrets/pw"},
		{"absolute target", "[{source: db_pw, target: /etc/pw}]", "/etc/pw"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := load(t, "services:\n  db: {image: x, secrets: "+tc.ref+"}\nsecrets: {db_pw: {file: ./pw.txt}}\n")
			got := p.Services["db"].Volumes
			want := []Volume{{Source: filepath.Join(p.Dir, "pw.txt"), Target: tc.target, Bind: true, RO: true}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("volumes = %+v, want %+v", got, want)
			}
			if !p.Services["db"].HasBind() {
				t.Error("a service with a file secret should stay on this machine, as with any bind mount")
			}
		})
	}
}

func TestLoad_ContainerNameOfAnother_Refused(t *testing.T) {
	t.Parallel()
	f := filepath.Join(t.TempDir(), "compose.yaml")
	if err := os.WriteFile(f, []byte("services:\n  db: {image: x, container_name: api}\n  api: {image: y}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(f); err == nil || !strings.Contains(err.Error(), "container_name api is also api's name") {
		t.Errorf("err = %v, want a refusal of db's container_name", err)
	}
}

func TestLoad_ContainerName_IsAlias(t *testing.T) {
	t.Parallel()
	p := load(t, "services:\n  db: {image: x, container_name: app-db}\n  web: {image: y, container_name: web}\n")
	if got := p.Services["db"].Aliases; !reflect.DeepEqual(got, []string{"app-db"}) {
		t.Errorf("db aliases = %v, want [app-db]", got)
	}
	if got := p.Services["web"].Aliases; got != nil {
		t.Errorf("web aliases = %v, want none: its container_name is its name", got)
	}
}
