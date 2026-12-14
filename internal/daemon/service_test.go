package daemon

import (
	"runtime"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/config"
)

func TestServiceFile_EnvFile_DaemonReadsTheSameSettings(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no login service on " + runtime.GOOS)
	}
	cfg := config.Config{Dir: "/tmp/dx & co"}
	tests := []struct {
		name    string
		envFile string
		want    []string
	}{
		{"without an env file", "", []string{"/opt/displacer", "daemon"}},
		{"with an env file", "/etc/dx.env", []string{"/opt/displacer", "--env-file", "/etc/dx.env", "daemon"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path, content, err := ServiceFile("/opt/displacer", cfg, tt.envFile)
			if err != nil {
				t.Fatal(err)
			}
			if path == "" {
				t.Error("no path")
			}
			for _, w := range tt.want {
				if !strings.Contains(content, w) {
					t.Errorf("content lacks %q:\n%s", w, content)
				}
			}
			if !strings.Contains(content, "DISPLACER_CONFIG_DIR") {
				t.Errorf("content doesn't pass the config directory:\n%s", content)
			}
			if runtime.GOOS == "darwin" && !strings.Contains(content, "/tmp/dx &amp; co") {
				t.Errorf("config directory not escaped for the plist:\n%s", content)
			}
		})
	}
}

func TestHostTag_Tags_VendorKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		tags []string
		want string
	}{
		{"none", nil, ""},
		{"a host: tag", []string{"gpu", "host:Hetzner"}, "hetzner"},
		{"a vendor's key", []string{"db", "AWS"}, "aws"},
		{"the first that says wins", []string{"apple", "host:linux"}, "apple"},
		{"an unknown tag", []string{"fast"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := hostTag(tt.tags); got != tt.want {
				t.Errorf("hostTag(%v) = %q, want %q", tt.tags, got, tt.want)
			}
		})
	}
}
