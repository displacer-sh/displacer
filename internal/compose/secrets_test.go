package compose

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// loadWithEnv is load with env as the only interpolation variables.
func loadWithEnv(t *testing.T, yml string, env map[string]string) (*Project, error) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "compose.yaml")
	if err := os.WriteFile(f, []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadEnv(f, env)
}

// fileDefs is top-level secrets and configs of every source.
const fileDefs = `secrets:
  db_pw: {file: ./pw.txt}
  env_pw: {environment: PW}
configs:
  nginx: {file: ./nginx.conf}
  inline: {content: "listen 80;\n"}
  env_conf: {environment: CONF}
`

func TestLoad_SecretsAndConfigs_SentWithService(t *testing.T) {
	t.Parallel()
	env := map[string]string{"PW": "from-env", "CONF": "a=b"}
	for _, tc := range []struct {
		name, refs string
		want       Secret // File is relative to the project dir
	}{
		{"secret short", "secrets: [db_pw]", Secret{Kind: "secret", Name: "db_pw", File: "pw.txt", Target: "/run/secrets/db_pw"}},
		{"secret relative target", "secrets: [{source: db_pw, target: pw}]", Secret{Kind: "secret", Name: "db_pw", File: "pw.txt", Target: "/run/secrets/pw"}},
		{"secret absolute target", "secrets: [{source: db_pw, target: /etc/pw}]", Secret{Kind: "secret", Name: "db_pw", File: "pw.txt", Target: "/etc/pw"}},
		{"secret mode and owner", "secrets: [{source: db_pw, uid: '999', gid: '999', mode: 0400}]", Secret{Kind: "secret", Name: "db_pw", File: "pw.txt", Target: "/run/secrets/db_pw", Mode: 0o400, UID: "999", GID: "999"}},
		{"secret from environment", "secrets: [env_pw]", Secret{Kind: "secret", Name: "env_pw", Content: []byte("from-env"), Target: "/run/secrets/env_pw"}},
		{"config short", "configs: [nginx]", Secret{Kind: "config", Name: "nginx", File: "nginx.conf", Target: "/nginx"}},
		{"config relative target", "configs: [{source: nginx, target: nginx.conf}]", Secret{Kind: "config", Name: "nginx", File: "nginx.conf", Target: "/nginx.conf"}},
		{"config absolute target", "configs: [{source: nginx, target: /etc/nginx/conf.d/default.conf}]", Secret{Kind: "config", Name: "nginx", File: "nginx.conf", Target: "/etc/nginx/conf.d/default.conf"}},
		{"config inline with mode", "configs: [{source: inline, target: /init.sh, mode: 0555, uid: '70'}]", Secret{Kind: "config", Name: "inline", Content: []byte("listen 80;\n"), Target: "/init.sh", Mode: 0o555, UID: "70"}},
		{"config from environment", "configs: [env_conf]", Secret{Kind: "config", Name: "env_conf", Content: []byte("a=b"), Target: "/env_conf"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, err := loadWithEnv(t, "services:\n  db: {image: x, volumes: [data:/var/lib/mysql], "+tc.refs+"}\nvolumes: {data: {}}\n"+fileDefs, env)
			if err != nil {
				t.Fatal(err)
			}
			s := p.Services["db"]
			if tc.want.File != "" {
				tc.want.File = filepath.Join(p.Dir, tc.want.File)
			}
			if !reflect.DeepEqual(s.Secrets, []Secret{tc.want}) {
				t.Errorf("secrets = %+v, want %+v (contents %q)", s.Secrets, tc.want, tc.want.Content)
			}
			if s.HasBind() || s.Tied() != "" {
				t.Errorf("a secret or config alone shouldn't keep db here: HasBind %v, Tied %q", s.HasBind(), s.Tied())
			}
		})
	}
}

func TestLoad_ReadOnlyRoot_FileMountedAndTied(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, refs, file, target, tied string
	}{
		{"secret", "secrets: [db_pw]", "pw.txt", "/run/secrets/db_pw", "secret db_pw"},
		{"config", "configs: [{source: nginx, target: /etc/nginx/nginx.conf}]", "nginx.conf", "/etc/nginx/nginx.conf", "config nginx"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, err := loadWithEnv(t, "services:\n  db: {image: x, read_only: true, "+tc.refs+"}\n"+fileDefs, map[string]string{"PW": "", "CONF": ""})
			if err != nil {
				t.Fatal(err)
			}
			s := p.Services["db"]
			want := []Volume{{Source: filepath.Join(p.Dir, tc.file), Target: tc.target, Bind: true, RO: true, Secret: tc.tied}}
			if !reflect.DeepEqual(s.Volumes, want) || s.Secrets != nil {
				t.Errorf("volumes = %+v, secrets = %+v; want only the bind mount %+v", s.Volumes, s.Secrets, want)
			}
			if got := s.Tied(); !strings.Contains(got, "mounts "+tc.tied) || strings.Contains(got, "bind-mounts") {
				t.Errorf("Tied() = %q, want it to name %s", got, tc.tied)
			}
		})
	}
}

func TestLoad_SecretsAndConfigs_Refused(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, svc, defs string
		env             map[string]string
		want            string
	}{
		{"bad owner", "secrets: [{source: pw, uid: mysql}]", "secrets: {pw: {file: ./pw}}", nil, `secrets: pw: uid "mysql" isn't a number`},
		{"external secret", "secrets: [pw]", "secrets: {pw: {external: true}}", nil, "secrets: pw is external"},
		{"external config", "configs: [c]", "configs: {c: {external: true}}", nil, "configs: c is external"},
		{"config env unset", "configs: [c]", "configs: {c: {environment: NOPE}}", nil, "environment variable NOPE, which isn't set"},
		{"secret env unset", "secrets: [s]", "secrets: {s: {environment: NOPE}}", nil, "environment variable NOPE, which isn't set"},
		{"same target", "secrets: [{source: a, target: /x}], configs: [{source: b, target: /x}]", "secrets: {a: {file: ./a}}\nconfigs: {b: {content: b}}", nil, "configs: b: target /x is also secret a's"},
		{"inline with read_only", "read_only: true, configs: [c]", "configs: {c: {content: x}}", nil, "configs: c: with read_only: true nothing can be copied"},
		{"env secret with read_only", "read_only: true, secrets: [s]", "secrets: {s: {environment: PW}}", map[string]string{"PW": "x"}, "secrets: s: with read_only: true nothing can be copied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := loadWithEnv(t, "services:\n  db: {image: x, "+tc.svc+"}\n"+tc.defs+"\n", tc.env)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestSecret_Formatted_LeavesOutContents(t *testing.T) {
	t.Parallel()
	s := Secret{Kind: "config", Name: "init", Content: []byte("hunter2"), Target: "/init.sh"}
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		if got := fmt.Sprintf(format, []Secret{s}); strings.Contains(got, "hunter2") || !strings.Contains(got, "config init") {
			t.Errorf("%s = %s, want the config named without its contents", format, got)
		}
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
