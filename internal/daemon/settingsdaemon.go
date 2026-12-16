package daemon

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"time"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/dockerapi"
)

// SetEnvFile says which env file the daemon's settings are read from and
// written to; without one Settings can't change anything.
func (d *Daemon) SetEnvFile(path string) { d.envFile = path }

// Settings is the daemon's settings, and what its env file says now.
func (d *Daemon) Settings() SettingsState {
	st := SettingsState{Config: d.cfg, EnvFile: d.envFile, File: map[string]string{},
		Facts: settingsFacts(d.cfg, d.nodeName, os.Getpid(), d.started)}
	if d.envFile == "" {
		return st
	}
	if f, err := config.ReadEnvFile(d.envFile); err != nil {
		st.FileError = err.Error()
	} else {
		st.File = f
	}
	return st
}

// WriteSettings sets variables in the env file; they apply at the next
// start. A new Docker socket is tried first: the daemon doesn't start
// without Docker, and then the app would have nothing to change it back
// with. A node name a team machine has is refused: this machine would
// stand in for it.
func (d *Daemon) WriteSettings(set map[string]string) error {
	if name := set["DISPLACER_NODE"]; name != "" && name != d.nodeName {
		if _, ok, _ := d.server(name); ok {
			return fmt.Errorf("not saved: %s is a team machine's name; give this computer another", name)
		}
	}
	if host, ok := set["DOCKER_HOST"]; ok {
		if err := tryDocker(host); err != nil {
			return fmt.Errorf("not saved: Docker doesn't answer at %s, and the daemon can't start without it: %w", cmp.Or(host, "any of the usual sockets"), err)
		}
	}
	if err := config.WriteEnvFile(d.envFile, set); err != nil {
		return err
	}
	d.log.Info("settings saved", "file", d.envFile, "changed", len(set))
	return nil
}

// tryDocker says whether Docker answers at host ("" finds the usual
// sockets), as the daemon will ask when it starts.
func tryDocker(host string) error {
	c, err := dockerapi.New(host)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.Ping(ctx)
}
