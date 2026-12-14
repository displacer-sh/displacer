package cli

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aead.dev/minisign"

	"displacer.sh/displacer/internal/config"
)

// pubFile writes a minisign .pub file for a new key and returns its path
// and key line.
func pubFile(t *testing.T, seed byte) (string, string) {
	t.Helper()
	pub, _, err := minisign.GenerateEdDSAKey(bytes.NewReader(bytes.Repeat([]byte{seed}, 256)))
	if err != nil {
		t.Fatal(err)
	}
	text, err := pub.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "release.pub")
	if err := os.WriteFile(path, text, 0o644); err != nil {
		t.Fatal(err)
	}
	return path, pub.String()
}

func TestReleaseKeys_Cases_Expected(t *testing.T) {
	t.Parallel()
	fileA, lineA := pubFile(t, 1)
	_, lineB := pubFile(t, 2)
	tests := []struct {
		name            string
		settings, files []string
		want            []string // the env file's keys; nil with wantErr
		wantErr         bool
	}{
		{name: "none", wantErr: true},
		{name: "a file", files: []string{fileA}, want: []string{lineA}},
		{name: "a setting and a file", settings: []string{lineB}, files: []string{fileA}, want: []string{lineB, lineA}},
		{name: "the same key twice", settings: []string{lineA}, files: []string{fileA}, want: []string{lineA}},
		{name: "a missing file", files: []string{filepath.Join(t.TempDir(), "none.pub")}, wantErr: true},
		{name: "a file that isn't a key", files: []string{writeTemp(t, "nope")}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			keys, env, err := releaseKeys(tt.settings, tt.files)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if tt.wantErr {
				return
			}
			if strings.Join(env, ",") != strings.Join(tt.want, ",") || len(keys) != len(tt.want) {
				t.Errorf("env keys %v (%d for the script), want %v", env, len(keys), tt.want)
			}
		})
	}
}

func writeTemp(t *testing.T, s string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoopbackAddr_Cases_Expected(t *testing.T) {
	t.Parallel()
	tests := map[string]bool{
		"127.0.0.1:7600": true, "[::1]:7600": true, "localhost:7600": true,
		"hub.example.com:7600": false, "10.0.0.5:7600": false, "no-port": false,
	}
	for addr, want := range tests {
		if got := loopbackAddr(addr); got != want {
			t.Errorf("loopbackAddr(%q) = %v, want %v", addr, got, want)
		}
	}
}

// Once the machine joins, the spent credential leaves the env file and
// the other settings stay as they were.
func TestForgetProvision_EnvFile_LosesOnlyTheCredential(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "agent.env")
	const cred = "dxp1.0123456789abcdef0123456789abcdef.1797328800.AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	before := "# settings\nDISPLACER_AGENT_NAME=gpu\nDISPLACER_AGENT_PROVISION=" + cred + "\nDISPLACER_HUB=h:7600\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	e := &env{envFile: path, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	e.cfg.Agent.Provision = cred
	forgetProvision(e)
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "# settings\nDISPLACER_AGENT_NAME=gpu\nDISPLACER_HUB=h:7600\n"; string(got) != want {
		t.Errorf("env file:\n%s\nwant:\n%s", got, want)
	}
	vars, _ := config.ReadEnvFile(path)
	if _, ok := vars["DISPLACER_AGENT_PROVISION"]; ok {
		t.Error("the credential is still there")
	}
	forgetProvision(e) // again: nothing to do, nothing changes
	if again, _ := os.ReadFile(path); !bytes.Equal(again, got) {
		t.Error("a second call changed the file")
	}
}
