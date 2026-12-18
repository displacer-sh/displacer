package node

import (
	"context"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestRunService_FileSecrets_CopiedBeforeStart(t *testing.T) {
	tests := []struct {
		name     string
		secret   wire.SecretFile
		wantMode int64
		wantUID  int
	}{
		{"defaults", wire.SecretFile{Name: "pw", Target: "/run/secrets/pw", Data: []byte("hunter2")}, 0o444, 0},
		{"mode and owner", wire.SecretFile{Name: "pw", Target: "/etc/app/pw", Data: []byte("hunter2"), Mode: 0o400, UID: "999", GID: "999"}, 0o400, 999},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, d := newFakeDocker(t)
			r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
			spec := wire.ServiceSpec{Project: "demo", Service: "db", Image: "x", Pull: true, Secrets: []wire.SecretFile{tt.secret}}
			if err := r.RunService(context.Background(), spec); err != nil {
				t.Fatal(err)
			}
			c := f.containers[f.created[0].Name]
			hd := c.files[tt.secret.Target]
			if hd == nil || string(c.data[tt.secret.Target]) != "hunter2" {
				t.Fatalf("files %v, want the secret at %s", c.files, tt.secret.Target)
			}
			if hd.Mode != tt.wantMode || hd.Uid != tt.wantUID || hd.Gid != tt.wantUID {
				t.Errorf("mode %o uid %d gid %d, want %o and %d", hd.Mode, hd.Uid, hd.Gid, tt.wantMode, tt.wantUID)
			}
			if c.copiedRunning || !c.running {
				t.Errorf("copied while running %v, running %v: want the files in before it starts", c.copiedRunning, c.running)
			}
			for k, v := range f.created[0].Labels {
				if strings.Contains(v, "hunter2") {
					t.Errorf("label %s holds the secret", k)
				}
			}
			if strings.Contains(strings.Join(f.created[0].Env, " "), "hunter2") {
				t.Error("the environment holds the secret")
			}
		})
	}
}

func TestSecretFiles_Bad_Refused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		secret wire.SecretFile
		want   string
	}{
		{"relative target", wire.SecretFile{Name: "pw", Target: "run/pw"}, "isn't an absolute file path"},
		{"root target", wire.SecretFile{Name: "pw", Target: "/"}, "isn't an absolute file path"},
		{"too big", wire.SecretFile{Name: "pw", Target: "/pw", Data: make([]byte, wire.MaxSecretSize+1)}, "over the 1024 KiB"},
		{"named uid", wire.SecretFile{Name: "pw", Target: "/pw", UID: "mysql"}, `uid: "mysql" isn't a number`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := secretFiles([]wire.SecretFile{tt.secret}); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
