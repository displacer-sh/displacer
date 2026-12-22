package provision

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aead.dev/minisign"
	"go.yaml.in/yaml/v4"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// testKey is a release key made from fixed bytes, so the golden files are
// stable.
func testKey(t *testing.T, seed byte) (ReleaseKey, minisign.PrivateKey) {
	t.Helper()
	pub, priv, err := minisign.GenerateEdDSAKey(bytes.NewReader(bytes.Repeat([]byte{seed}, 256)))
	if err != nil {
		t.Fatal(err)
	}
	k, err := NewReleaseKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k, priv
}

func testOptions(t *testing.T) Options {
	k, _ := testKey(t, 7)
	return Options{Name: "gpu-1", Team: "personal",
		Credential: Credential{Root: root, Expires: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC), Code: strings.Repeat("A", 43)},
		Hub:        "hub.example.com:7443", HubToken: "9a1e0c", HubFingerprint: strings.Repeat("ab", 32), UpdateURL: "https://get.example.com/stable/manifest.json",
		Keys: []ReleaseKey{k}, EnvKeys: []string{k.Line}}
}

func TestUserData_BothFormats_MatchGolden(t *testing.T) {
	t.Parallel()
	tests := []struct{ format, file string }{
		{FormatCloudInit, "cloud-init.golden"},
		{FormatScript, "setup.sh.golden"},
	}
	for _, tt := range tests {
		t.Run(tt.format, func(t *testing.T) {
			t.Parallel()
			got, err := UserData(testOptions(t), tt.format)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("testdata", tt.file)
			if *update {
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (go test ./internal/provision -run Golden -update writes it)", err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s differs from %s; if the change is meant, rerun with -update\n%s", tt.format, path, got)
			}
		})
	}
}

// cloudConfig is the part of #cloud-config the user-data uses.
type cloudConfig struct {
	WriteFiles []struct {
		Path        string `yaml:"path"`
		Permissions string `yaml:"permissions"`
		Content     string `yaml:"content"`
	} `yaml:"write_files"`
	RunCmd [][]string `yaml:"runcmd"`
}

// The script writes each file the cloud-init form does, byte for byte.
func TestUserData_CloudInit_ParsesAndMatchesScript(t *testing.T) {
	t.Parallel()
	o := testOptions(t)
	ci, err := UserData(o, FormatCloudInit)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(ci, []byte("#cloud-config\n")) {
		t.Fatal("not #cloud-config")
	}
	var cc cloudConfig
	if err := yaml.Unmarshal(ci, &cc); err != nil {
		t.Fatalf("not YAML: %v", err)
	}
	script, err := UserData(o, FormatScript)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range cc.WriteFiles {
		files[f.Path] = f.Content
		if !bytes.Contains(script, []byte("\n"+f.Content+"DISPLACER_EOF\n")) {
			t.Errorf("the script doesn't write %s as cloud-init does", f.Path)
		}
	}
	env := files["/etc/displacer/agent.env"]
	for _, want := range []string{"DISPLACER_AGENT_NAME=gpu-1\n", "DISPLACER_AGENT_LISTEN=none\n", "DISPLACER_HUB=hub.example.com:7443\n",
		"DISPLACER_HUB_TOKEN=9a1e0c\n", "DISPLACER_AGENT_PROVISION=" + o.Credential.String() + "\n",
		"DISPLACER_UPDATE_URL=" + o.UpdateURL + "\n", "DISPLACER_UPDATE_KEYS=" + o.Keys[0].Line + "\n"} {
		if !strings.Contains(env, want) {
			t.Errorf("agent.env lacks %q:\n%s", want, env)
		}
	}
	if !strings.Contains(files["/usr/local/lib/displacer/displacer-agent.service"], "DISPLACER_ENV_FILE=/etc/displacer/agent.env") {
		t.Error("the unit doesn't name the env file, so the agent can't remove the spent code")
	}
	if len(cc.RunCmd) != 1 || strings.Join(cc.RunCmd[0], " ") != "sh /usr/local/lib/displacer/install.sh" {
		t.Errorf("runcmd = %v", cc.RunCmd)
	}
}

func TestUserData_BadOptions_Refused(t *testing.T) {
	t.Parallel()
	k, _ := testKey(t, 7)
	ed := func(f func(*Options)) Options { o := testOptions(t); f(&o); return o }
	tests := []struct {
		name   string
		o      Options
		format string
	}{
		{"bad name", ed(func(o *Options) { o.Name = "-x" }), FormatCloudInit},
		{"bad hub fingerprint", ed(func(o *Options) { o.HubFingerprint = "AB" }), FormatCloudInit},
		{"reboot window past midnight", ed(func(o *Options) { o.RebootWindow = "24:00" }), FormatCloudInit},
		{"reboot window not HH:MM", ed(func(o *Options) { o.RebootWindow = "3:30" }), FormatScript},
		{"reboot window with a quote", ed(func(o *Options) { o.RebootWindow = "03:30'" }), FormatScript},
		{"no hub", ed(func(o *Options) { o.Hub = "" }), FormatCloudInit},
		{"nothing to install", ed(func(o *Options) { o.UpdateURL = "" }), FormatCloudInit},
		{"no key", ed(func(o *Options) { o.Keys = nil }), FormatCloudInit},
		{"plain http channel", ed(func(o *Options) { o.UpdateURL = "http://get.example.com/m.json" }), FormatCloudInit},
		{"plain http binary", ed(func(o *Options) { o.BinaryURL = "http://get.example.com/displacer" }), FormatCloudInit},
		{"a token needing quotes", ed(func(o *Options) { o.HubToken = "a b" }), FormatCloudInit},
		{"unknown format", ed(func(o *Options) { o.Keys = []ReleaseKey{k} }), "ignition"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := UserData(tt.o, tt.format); err == nil {
				t.Error("rendered")
			}
		})
	}
}

func TestUserData_BinaryURL_LoopbackHTTPAndNoChannel(t *testing.T) {
	t.Parallel()
	o := testOptions(t)
	o.UpdateURL, o.BinaryURL = "", "http://127.0.0.1:27650/displacer-linux-{arch}"
	got, err := UserData(o, FormatScript)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, []byte("binary_url='http://127.0.0.1:27650/displacer-linux-{arch}'")) {
		t.Error("the binary URL isn't in the script")
	}
	if bytes.Contains(got, []byte("DISPLACER_UPDATE_URL=")) {
		t.Error("an agent with no channel was given one")
	}
}

// The script compares the key ID bytes as they sit in the signature:
// little endian, as minisign writes them.
func TestNewReleaseKey_EdDSAKey_IDAsSignaturesCarryIt(t *testing.T) {
	t.Parallel()
	k, priv := testKey(t, 9)
	sig := minisign.Sign(priv, []byte("manifest"))
	var s minisign.Signature
	if err := s.UnmarshalText(sig); err != nil {
		t.Fatal(err)
	}
	var le [8]byte
	for i := range le {
		le[i] = byte(s.KeyID >> (8 * i))
	}
	if got := hexOf(le[:]); got != k.ID {
		t.Errorf("key ID %s, signature carries %s", k.ID, got)
	}
}

func hexOf(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, 2*len(b))
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&15])
	}
	return string(out)
}
