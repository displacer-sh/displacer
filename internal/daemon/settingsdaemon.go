package daemon

import (
	"os"

	"displacer.sh/displacer/internal/config"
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
// start.
func (d *Daemon) WriteSettings(set map[string]string) error {
	if err := config.WriteEnvFile(d.envFile, set); err != nil {
		return err
	}
	d.log.Info("settings saved", "file", d.envFile, "changed", len(set))
	return nil
}
