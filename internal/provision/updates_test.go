package provision

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Security updates are on in both forms, from security origins only. The
// server reboots for one only when given a window, and then only in it.
func TestUserData_SecurityUpdates_RebootOnlyInWindow(t *testing.T) {
	t.Parallel()
	always := []string{
		"apt-get install -y -q unattended-upgrades",
		"#clear Unattended-Upgrade::Origins-Pattern;",
		"systemctl enable --now apt-daily.timer apt-daily-upgrade.timer",
		"upgrade_type = security",
	}
	tests := []struct {
		window string
		want   []string
		absent []string
	}{
		{"", []string{`Unattended-Upgrade::Automatic-Reboot "false";`, "reboot_window=''"}, nil},
		{"03:30", []string{`Unattended-Upgrade::Automatic-Reboot "true";`,
			`Unattended-Upgrade::Automatic-Reboot-Time \"$reboot_window\";`, "reboot_window='03:30'",
			`"OnCalendar=*-*-* $reboot_window:00"`}, nil},
	}
	for _, tt := range tests {
		for _, format := range []string{FormatCloudInit, FormatScript} {
			t.Run(format+" "+tt.window, func(t *testing.T) {
				t.Parallel()
				o := testOptions(t)
				o.RebootWindow = tt.window
				got, err := UserData(o, format)
				if err != nil {
					t.Fatal(err)
				}
				for _, w := range append(append([]string{}, always...), tt.want...) {
					if !strings.Contains(string(got), w) {
						t.Errorf("no %q", w)
					}
				}
			})
		}
	}
}

// The rendered script is valid sh.
func TestUserData_Script_ValidSh(t *testing.T) {
	t.Parallel()
	o := testOptions(t)
	o.RebootWindow = "04:15"
	got, err := UserData(o, FormatScript)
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
