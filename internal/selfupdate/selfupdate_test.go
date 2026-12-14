package selfupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aead.dev/minisign"

	"displacer.sh/displacer/internal/release"
)

// channel is a release channel on a local HTTP server: a manifest, its
// signature and one binary.
type channel struct {
	manifest, sig, binary []byte
}

func (c *channel) serve(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stable/manifest.json":
			w.Write(c.manifest)
		case "/stable/manifest.json.minisig":
			w.Write(c.sig)
		case "/stable/displacer-new":
			w.Write(c.binary)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/stable/manifest.json"
}

func newKey(t *testing.T) (minisign.PublicKey, minisign.PrivateKey) {
	t.Helper()
	pub, priv, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

// fixture is an agent at 0.1.0 with a binary on disk, and a channel
// offering 0.2.0 signed by the trusted key.
type fixture struct {
	ch        channel
	m         release.Manifest
	trusted   minisign.PublicKey
	signer    minisign.PrivateKey
	exe, dir  string
	oldBinary []byte
}

func newFixture(t *testing.T) *fixture {
	pub, priv := newKey(t)
	f := &fixture{trusted: pub, signer: priv, dir: t.TempDir(), oldBinary: []byte("displacer 0.1.0")}
	f.exe = filepath.Join(t.TempDir(), "displacer")
	if err := os.WriteFile(f.exe, f.oldBinary, 0o755); err != nil {
		t.Fatal(err)
	}
	f.ch.binary = []byte("displacer 0.2.0")
	sum := sha256.Sum256(f.ch.binary)
	f.m = release.Manifest{Format: 1, Version: "0.2.0", Proto: 1, Issued: time.Now().UTC(),
		Artifacts: map[string]release.Artifact{"linux-amd64": {URL: "displacer-new", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(f.ch.binary))}}}
	return f
}

// sign writes the manifest and signs it with key.
func (f *fixture) sign(t *testing.T, key minisign.PrivateKey) {
	t.Helper()
	b, err := f.m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	f.ch.manifest, f.ch.sig = b, minisign.Sign(key, b)
}

func (f *fixture) updater(t *testing.T, url string) *Updater {
	t.Helper()
	u, err := New(Options{URL: url, Keys: []minisign.PublicKey{f.trusted}, StateDir: f.dir, Exe: f.exe,
		Version: "0.1.0", Proto: 1, Platform: "linux-amd64",
		// The "binary" is its own version line, as `agent update --preflight` prints.
		Preflight: func(_ context.Context, bin string) (string, error) {
			b, err := os.ReadFile(bin)
			if err != nil {
				return "", err
			}
			return strings.Fields(string(b))[1], nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestUpdater_Cases_OnlyTrustedNewerBuildsInstalled(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(t *testing.T, f *fixture)
		want  error  // nil: installed
		msg   string // part of the error, when want is nil but it must fail
	}{
		{"valid update", func(t *testing.T, f *fixture) { f.sign(t, f.signer) }, nil, ""},
		{"bad signature", func(t *testing.T, f *fixture) {
			f.sign(t, f.signer)
			f.ch.manifest = bytes.Replace(f.ch.manifest, []byte(`"proto": 1`), []byte(`"proto": 1 `), 1)
		}, release.ErrBadSignature, ""},
		{"wrong sha256", func(t *testing.T, f *fixture) {
			f.sign(t, f.signer)
			f.ch.binary = []byte("Displacer 0.2.0") // the signed size, other bytes
		}, nil, "sha256"},
		{"downgrade", func(t *testing.T, f *fixture) { f.m.Version = "0.0.9"; f.sign(t, f.signer) }, release.ErrDowngrade, ""},
		{"unknown key", func(t *testing.T, f *fixture) {
			_, other := newKey(t)
			f.sign(t, other)
		}, release.ErrUnknownKey, ""},
		{"protocol level out of the window", func(t *testing.T, f *fixture) {
			f.m.Proto, f.m.MinProto = 2, 2
			f.sign(t, f.signer)
		}, release.ErrProto, ""},
		{"binary says another version", func(t *testing.T, f *fixture) {
			f.ch.binary = []byte("displacer 0.3.0")
			sum := sha256.Sum256(f.ch.binary)
			a := f.m.Artifacts["linux-amd64"]
			a.SHA256 = hex.EncodeToString(sum[:])
			f.m.Artifacts["linux-amd64"] = a
			f.sign(t, f.signer)
		}, nil, "not 0.2.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			tt.setup(t, f)
			u := f.updater(t, f.ch.serve(t))
			p, err := u.Check(t.Context())
			if err == nil {
				err = u.Apply(t.Context(), p)
			}
			got, _ := os.ReadFile(f.exe)
			if tt.want == nil && tt.msg == "" {
				if err != nil {
					t.Fatalf("update: %v", err)
				}
				if string(got) != "displacer 0.2.0" {
					t.Fatalf("exe = %q, want the new binary", got)
				}
				if prev, _ := os.ReadFile(f.exe + ".prev"); !bytes.Equal(prev, f.oldBinary) {
					t.Fatalf("prev = %q, want the old binary", prev)
				}
				if st, _ := loadState(f.dir); st.Pending == nil || st.Pending.To != "0.2.0" || st.Pending.From != "0.1.0" {
					t.Fatalf("state = %+v, want 0.1.0 -> 0.2.0 pending", st)
				}
				return
			}
			switch {
			case err == nil:
				t.Fatal("updated, want a refusal")
			case tt.want != nil && !errors.Is(err, tt.want):
				t.Fatalf("err = %v, want %v", err, tt.want)
			case tt.msg != "" && !strings.Contains(err.Error(), tt.msg):
				t.Fatalf("err = %v, want it to mention %q", err, tt.msg)
			}
			if !bytes.Equal(got, f.oldBinary) {
				t.Fatalf("exe = %q after a refusal, want the old binary", got)
			}
			if leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(f.exe), ".displacer-update-*")); len(leftovers) != 0 {
				t.Fatalf("left %v behind", leftovers)
			}
		})
	}
}

func TestOnce_RolledBackVersion_NotReinstalled(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.sign(t, f.signer)
	if err := (State{Format: 1, Bad: []string{"0.2.0"}}).save(f.dir); err != nil {
		t.Fatal(err)
	}
	u := f.updater(t, f.ch.serve(t))
	if _, ok := u.Once(t.Context(), true); ok {
		t.Fatal("installed a version that was rolled back")
	}
}

func TestOnce_InstallOff_OnlyReports(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.sign(t, f.signer)
	u := f.updater(t, f.ch.serve(t))
	if _, ok := u.Once(t.Context(), false); ok {
		t.Fatal("installed with install off")
	}
	if got, _ := os.ReadFile(f.exe); !bytes.Equal(got, f.oldBinary) {
		t.Fatalf("exe = %q", got)
	}
}

func TestCheckURL_Schemes_HTTPSOrLoopback(t *testing.T) {
	t.Parallel()
	tests := []struct {
		url string
		ok  bool
	}{
		{"https://get.example.com/stable/manifest.json", true},
		{"http://127.0.0.1:57800/manifest.json", true},
		{"http://localhost:57800/manifest.json", true},
		{"http://[::1]:57800/manifest.json", true},
		{"http://get.example.com/stable/manifest.json", false},
		{"http://10.0.0.1/manifest.json", false},
		{"file:///etc/passwd", false},
		{"https:///nohost", false},
	}
	for _, tt := range tests {
		if err := CheckURL(tt.url); (err == nil) != tt.ok {
			t.Errorf("CheckURL(%q) = %v, want ok %v", tt.url, err, tt.ok)
		}
	}
}

func TestResolve_RelativeArtifact_NextToManifest(t *testing.T) {
	t.Parallel()
	got, err := resolve("https://get.example.com/stable/manifest.json", "displacer-0.2.0-linux-amd64")
	if err != nil || got != "https://get.example.com/stable/displacer-0.2.0-linux-amd64" {
		t.Fatalf("resolve = %q, %v", got, err)
	}
	if _, err := resolve("https://get.example.com/stable/manifest.json", "http://evil.example.com/x"); err == nil {
		t.Fatal("resolved to plain http off loopback")
	}
}

func TestGet_Failures_URLSecretsMasked(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	u := &Updater{client: srv.Client()}
	tests := []struct{ name, url string }{
		{"a status", srv.URL + "/m.json?token=tok-sekrit"},
		{"no server", strings.Replace(closed.URL, "http://", "http://user:pw-sekrit@", 1) + "/m.json?sig=sig-sekrit"},
		{"not https", "http://user:pw-sekrit@example.com/m.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := u.get(t.Context(), tt.url, 10, io.Discard)
			if err == nil || strings.Contains(err.Error(), "sekrit") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
