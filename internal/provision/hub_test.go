package provision

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func testHubOptions(t *testing.T) HubOptions {
	k, _ := testKey(t, 7)
	return HubOptions{Token: strings.Repeat("5c", 24), UpdateURL: "https://get.example.com/stable/manifest.json",
		Keys: []ReleaseKey{k}, EnvKeys: []string{k.Line}}
}

func TestHubUserData_BothFormats_MatchGolden(t *testing.T) {
	t.Parallel()
	tests := []struct{ format, file string }{
		{FormatCloudInit, "hub-cloud-init.golden"},
		{FormatScript, "hub-setup.sh.golden"},
	}
	for _, tt := range tests {
		t.Run(tt.format, func(t *testing.T) {
			t.Parallel()
			got, err := HubUserData(testHubOptions(t), tt.format)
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

// The cloud-init form parses, writes what a hub needs, and the script writes
// the same files.
func TestHubUserData_CloudInit_ParsesAndMatchesScript(t *testing.T) {
	t.Parallel()
	o := testHubOptions(t)
	ci, err := HubUserData(o, FormatCloudInit)
	if err != nil {
		t.Fatal(err)
	}
	var cc cloudConfig
	if err := yaml.Unmarshal(ci, &cc); err != nil {
		t.Fatalf("not YAML: %v", err)
	}
	script, err := HubUserData(o, FormatScript)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range cc.WriteFiles {
		files[f.Path] = f.Content
		if f.Path == "/var/lib/displacer-hub/token" {
			continue // the script prints it, with no newline
		}
		if !bytes.Contains(script, []byte("\n"+f.Content+"DISPLACER_EOF\n")) {
			t.Errorf("the script doesn't write %s as cloud-init does", f.Path)
		}
	}
	if files["/var/lib/displacer-hub/token"] != o.Token {
		t.Errorf("token file = %q, want the token", files["/var/lib/displacer-hub/token"])
	}
	if !bytes.Contains(script, []byte("printf '%s' '"+o.Token+"' >/var/lib/displacer-hub/token")) {
		t.Error("the script doesn't write the token")
	}
	env := files["/etc/displacer/hub.env"]
	for _, want := range []string{"DISPLACER_UPDATE_URL=" + o.UpdateURL + "\n", "DISPLACER_UPDATE_KEYS=" + o.Keys[0].Line + "\n"} {
		if !strings.Contains(env, want) {
			t.Errorf("hub.env lacks %q:\n%s", want, env)
		}
	}
	install := files["/usr/local/lib/displacer/install.sh"]
	for _, want := range []string{"systemctl restart displacer-hub\n", "chmod 600 /etc/displacer/hub.env /var/lib/displacer-hub/token\n"} {
		if !strings.Contains(install, want) {
			t.Errorf("install.sh lacks %q", want)
		}
	}
	for _, unwanted := range []string{"displacer-agent", "docker=yes"} {
		if strings.Contains(install, unwanted) {
			t.Errorf("a hub's install.sh mentions %q", unwanted)
		}
	}
	if len(cc.RunCmd) != 1 || strings.Join(cc.RunCmd[0], " ") != "sh /usr/local/lib/displacer/install.sh" {
		t.Errorf("runcmd = %v", cc.RunCmd)
	}
}

// The hub's unit is deploy/linux's, so a hub set up either way runs alike.
func TestHubUnit_DeployFile_SameUnit(t *testing.T) {
	t.Parallel()
	body := func(s string) string { return s[strings.Index(s, "[Unit]"):] }
	got, err := render("hub.service", nil)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.FromSlash("../../deploy/linux/displacer-hub.service"))
	if err != nil {
		t.Fatal(err)
	}
	if body(got) != body(string(want)) {
		t.Error("templates/hub.service differs from deploy/linux/displacer-hub.service from [Unit] on")
	}
}

func TestHubUserData_BadOptions_Refused(t *testing.T) {
	t.Parallel()
	ed := func(f func(*HubOptions)) HubOptions { o := testHubOptions(t); f(&o); return o }
	tests := []struct {
		name   string
		o      HubOptions
		format string
	}{
		{"no token", ed(func(o *HubOptions) { o.Token = "" }), FormatCloudInit},
		{"short token", ed(func(o *HubOptions) { o.Token = "5c5c" }), FormatCloudInit},
		{"token with a quote", ed(func(o *HubOptions) { o.Token = strings.Repeat("5c", 23) + "'x" }), FormatScript},
		{"nothing to install", ed(func(o *HubOptions) { o.UpdateURL = "" }), FormatCloudInit},
		{"no key", ed(func(o *HubOptions) { o.Keys = nil }), FormatCloudInit},
		{"plain http channel", ed(func(o *HubOptions) { o.UpdateURL = "http://get.example.com/m.json" }), FormatCloudInit},
		{"bad reboot window", ed(func(o *HubOptions) { o.RebootWindow = "3:30" }), FormatScript},
		{"unknown format", testHubOptions(t), "ignition"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := HubUserData(tt.o, tt.format); err == nil {
				t.Error("rendered")
			}
		})
	}
}

// The script is valid sh, and so is the install script it writes.
func TestHubUserData_Script_ValidSh(t *testing.T) {
	t.Parallel()
	o := testHubOptions(t)
	o.RebootWindow = "04:15"
	got, err := HubUserData(o, FormatScript)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "setup.sh")
	if err := os.WriteFile(path, got, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("sh", "-n", path).CombinedOutput(); err != nil {
		t.Fatalf("sh -n: %v: %s", err, out)
	}
}

func TestNewHubToken_Twice_ValidAndDifferent(t *testing.T) {
	t.Parallel()
	a, b := NewHubToken(), NewHubToken()
	if !hubToken.MatchString(a) || !hubToken.MatchString(b) || a == b {
		t.Errorf("tokens %q and %q", a, b)
	}
}
