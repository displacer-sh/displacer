package daemon

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/config"
)

// launchdLabel is the LaunchAgent's label on macOS.
const launchdLabel = "io.displacer.daemon"

// ServiceFile returns where the login service definition goes and its
// contents: a LaunchAgent on macOS, a systemd user unit on Linux and WSL. The
// service runs `exe daemon` with the same config directory and env file as
// this command, so it reads the same settings.
func ServiceFile(exe string, cfg config.Config, envFile string) (path, content string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	args := []string{exe, "daemon"}
	if envFile != "" {
		args = []string{exe, "--env-file", envFile, "daemon"}
	}
	switch runtime.GOOS {
	case "darwin":
		var argXML strings.Builder
		for _, a := range args {
			fmt.Fprintf(&argXML, "\n    <string>%s</string>", xmlEscape(a))
		}
		env := fmt.Sprintf("\n  <key>EnvironmentVariables</key>\n  <dict>\n    <key>DISPLACER_CONFIG_DIR</key>\n    <string>%s</string>\n  </dict>", xmlEscape(cfg.Dir))
		logPath := cfg.DaemonLogPath()
		return filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist"), fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>%s</string>
  <key>ProgramArguments</key>
  <array>%s
  </array>%s
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <dict>
    <key>SuccessfulExit</key>
    <false/>
  </dict>
  <key>ThrottleInterval</key>
  <integer>10</integer>
  <key>StandardOutPath</key>
  <string>%s</string>
  <key>StandardErrorPath</key>
  <string>%s</string>
</dict>
</plist>
`, launchdLabel, argXML.String(), env, xmlEscape(logPath), xmlEscape(logPath)), nil
	case "linux":
		quoted := make([]string, len(args))
		for i, a := range args {
			quoted[i] = strconv.Quote(a)
		}
		env := "\nEnvironment=DISPLACER_CONFIG_DIR=" + strconv.Quote(cfg.Dir)
		return filepath.Join(home, ".config", "systemd", "user", "displacer.service"), fmt.Sprintf(`[Unit]
Description=displacer daemon

[Service]
ExecStart=%s%s
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, strings.Join(quoted, " "), env), nil
	}
	return "", "", fmt.Errorf("no login service support for %s; run `displacer daemon` yourself", runtime.GOOS)
}

// Install writes the login service and starts it.
func Install(exe string, cfg config.Config, envFile string) (string, error) {
	path, content, err := ServiceFile(exe, cfg, envFile)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		domain := "gui/" + strconv.Itoa(os.Getuid())
		_ = exec.Command("launchctl", "bootout", domain+"/"+launchdLabel).Run()
		if out, err := exec.Command("launchctl", "bootstrap", domain, path).CombinedOutput(); err != nil {
			return path, fmt.Errorf("launchctl bootstrap: %v: %s", err, strings.TrimSpace(string(out)))
		}
	case "linux":
		for _, args := range [][]string{{"--user", "daemon-reload"}, {"--user", "enable", "--now", "displacer.service"}} {
			if out, err := exec.Command("systemctl", args...).CombinedOutput(); err != nil {
				return path, fmt.Errorf("systemctl %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
			}
		}
	}
	return path, nil
}

// Uninstall stops the login service and removes its definition.
func Uninstall(cfg config.Config) (string, error) {
	path, _, err := ServiceFile("", cfg, "")
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("launchctl", "bootout", "gui/"+strconv.Itoa(os.Getuid())+"/"+launchdLabel).Run()
	case "linux":
		_ = exec.Command("systemctl", "--user", "disable", "--now", "displacer.service").Run()
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return path, err
	}
	return path, nil
}

// xmlEscape escapes s for a plist's text.
func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
