package controller

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

// secretProject is a project whose db reads file secret pw from a file
// holding data.
func secretProject(t *testing.T, data []byte) (*compose.Project, string) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "pw.txt")
	if err := os.WriteFile(f, data, 0o600); err != nil {
		t.Fatal(err)
	}
	p := testProject("db")
	p.Services["db"].Secrets = []compose.Secret{{Kind: "secret", Name: "pw", File: f, Target: "/run/secrets/pw", Mode: 0o400, UID: "999"}}
	return p, f
}

func TestReadSecrets_Files_FilledOrRefused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		data    []byte
		missing bool
		wantErr string
	}{
		{"small", []byte("hunter2\n"), false, ""},
		{"empty", []byte{}, false, ""},
		{"at the cap", bytes.Repeat([]byte("x"), wire.MaxSecretSize), false, ""},
		{"over the cap", bytes.Repeat([]byte("x"), wire.MaxSecretSize+1), false, "over the 1024 KiB"},
		{"missing", nil, true, "no such file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, f := secretProject(t, tt.data)
			if tt.missing {
				_ = os.Remove(f)
			}
			spec := SpecFor(p, "demo", "db")
			if len(spec.Secrets) != 1 || spec.Secrets[0].Data != nil {
				t.Fatalf("SpecFor secrets = %v, want one without contents", spec.Secrets)
			}
			named := spec
			err := ReadSecrets(p.Services["db"], &spec)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), "secret pw") {
					t.Errorf("err = %v, want one naming the secret and %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := spec.Secrets[0]
			if !bytes.Equal(got.Data, tt.data) || got.Target != "/run/secrets/pw" || got.Mode != 0o400 || got.UID != "999" {
				t.Errorf("secret = %v mode %o uid %q, want the file's contents at its target", got, got.Mode, got.UID)
			}
			if named.Secrets[0].Data != nil {
				t.Error("ReadSecrets changed an earlier copy of the spec")
			}
		})
	}
}

func TestFingerprintOf_SecretContents_ChangeItHashed(t *testing.T) {
	t.Parallel()
	p, f := secretProject(t, []byte("first-password"))
	c := New(Deps{Project: p})
	fp := func() string { return c.fingerprintOf("db", SpecFor(p, "demo", "db")) }
	first := fp()
	if first == "" || fp() != first {
		t.Fatalf("fingerprint %q isn't stable", first)
	}
	if strings.Contains(first, "first-password") {
		t.Errorf("fingerprint %q holds the secret", first)
	}
	if err := os.WriteFile(f, []byte("second-password"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fp() == first {
		t.Error("an edit to the secret file kept the fingerprint, so the service wouldn't start again")
	}
	_ = os.Remove(f)
	if got := fp(); got != "" {
		t.Errorf("fingerprint with the file gone = %q, want none (never matches)", got)
	}
}

func TestValidate_FileSecrets_NotTied(t *testing.T) {
	t.Parallel()
	p, _ := secretProject(t, []byte("pw"))
	if why := p.Services["db"].Tied(); why != "" {
		t.Errorf("a service with a file secret is tied: %s", why)
	}
	for _, tt := range []struct {
		name string
		caps wire.Caps
		want string // in the refusal; "" for none
	}{
		{"docker", wire.Caps{Engine: "docker", BindMounts: true, VolumeMoves: true}, ""},
		{"kubernetes", wire.Caps{Engine: "kubernetes", VolumeMoves: true, Unsupported: []string{"secrets"}}, "sets secrets, which kubernetes can't apply"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := canRun(p.Services["db"], "db", "box", tt.caps)
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestReadSecrets_InlineConfig_FilledOrRefused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		data    []byte
		wantErr string
	}{
		{"script", []byte("#!/bin/sh\necho hi\n"), ""},
		{"empty", []byte{}, ""},
		{"over the cap", bytes.Repeat([]byte("x"), wire.MaxSecretSize+1), "config init: its contents are over the 1024 KiB"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := testProject("db")
			p.Services["db"].Secrets = []compose.Secret{{Kind: "config", Name: "init", Content: tt.data, Target: "/docker-entrypoint-initdb.d/init.sh", Mode: 0o555}}
			spec := SpecFor(p, "demo", "db")
			err := ReadSecrets(p.Services["db"], &spec)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := spec.Secrets[0]
			if !bytes.Equal(got.Data, tt.data) || got.Target != "/docker-entrypoint-initdb.d/init.sh" || got.Mode != 0o555 {
				t.Errorf("file = %v mode %o, want the inline contents at the target", got, got.Mode)
			}
		})
	}
}

func TestCanRun_ConfigsOnKubernetes_RefusedByName(t *testing.T) {
	t.Parallel()
	kube := wire.Caps{Engine: "kubernetes", VolumeMoves: true, Unsupported: []string{"secrets"}}
	for _, tt := range []struct {
		name  string
		kinds []string
		want  string
	}{
		{"config", []string{"config"}, "sets configs, which kubernetes"},
		{"both", []string{"secret", "config"}, "sets secrets, configs, which kubernetes"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := testProject("db")
			for _, k := range tt.kinds {
				p.Services["db"].Secrets = append(p.Services["db"].Secrets, compose.Secret{Kind: k, Name: k, Content: []byte("x"), Target: "/" + k})
			}
			if err := canRun(p.Services["db"], "db", "box", kube); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
