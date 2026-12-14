package daemon

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/version"
)

// Settings: the daemon's DISPLACER_* variables as the app's Settings page
// shows and changes them. They are read once at startup from the process
// environment over the env file, so a change is written to the file and
// waits for a restart. The list is generated from config.Config's tags
// (config.Vars); settingDefs only says how each is labelled and drawn.

// Where a setting's value comes from.
const (
	SourceEnvironment = "environment" // the daemon's process environment, which wins over the file
	SourceFile        = "file"
	SourceDefault     = "default"
)

// Setting is one variable, as the form shows it.
type Setting struct {
	Env     string   `json:"env"`
	Label   string   `json:"label"`
	Desc    string   `json:"desc,omitempty"`
	Section string   `json:"section"`
	Group   string   `json:"group"`
	Kind    string   `json:"kind"` // text, short, long, select, segmented, switch, listen
	Options []string `json:"options,omitempty"`
	Unit    string   `json:"unit,omitempty"`
	// Value is what the daemon runs with; Default what it would with no
	// setting; File what the env file says ("" when it says nothing).
	Value   string `json:"value"`
	Default string `json:"default"`
	File    string `json:"file,omitempty"`
	Source  string `json:"source"`
	// ReadOnly: the page can't change it, and Why says why.
	ReadOnly bool   `json:"readOnly,omitempty"`
	Why      string `json:"why,omitempty"`
	// Restart: a change waits for the daemon to restart. Pending: the file
	// already says something else than the daemon runs with.
	Restart bool `json:"restart"`
	Pending bool `json:"pending,omitempty"`
	Secret  bool `json:"secret,omitempty"`
}

// DaemonFacts is what Settings says about the running daemon and its files.
type DaemonFacts struct {
	Version string    `json:"version"`
	Commit  string    `json:"commit"`
	Built   string    `json:"built,omitempty"`
	PID     int       `json:"pid"`
	Started time.Time `json:"started,omitzero"`
	Node    string    `json:"node"`
	Dir     string    `json:"dir"`
	Socket  string    `json:"socket"`
	Log     string    `json:"log"`
	Docker  string    `json:"docker"` // DOCKER_HOST, or "" when one is found
	Router  string    `json:"router"` // where the host router listens; "" nowhere
}

// SettingsAnswer is GET /app/v1/settings.
type SettingsAnswer struct {
	Vars    []Setting `json:"vars"`
	EnvFile string    `json:"envFile"` // "" when this daemon has none to write
	// FileError: the env file can't be read, or says something unusable.
	FileError string      `json:"fileError,omitempty"`
	Daemon    DaemonFacts `json:"daemon"`
}

// SettingsRequest is PUT /app/v1/settings: values to set (an empty one
// unsets) and variables to unset.
type SettingsRequest struct {
	Set   map[string]string `json:"set,omitempty"`
	Unset []string          `json:"unset,omitempty"`
}

// SettingError is a variable that can't take what it was sent.
type SettingError struct {
	Var     string `json:"var"`
	Message string `json:"message"`
}

// SettingsResult answers a PUT: nothing is written when Errors is not empty.
type SettingsResult struct {
	Saved    []string       `json:"saved"`
	Errors   []SettingError `json:"errors,omitempty"`
	Settings SettingsAnswer `json:"settings"`
}

// SettingsState is what a backend knows of its settings: the Config it
// runs with, its env file and the file's variables.
type SettingsState struct {
	Config    config.Config
	EnvFile   string
	File      map[string]string
	FileError string
	// InEnv says whether the process environment sets a variable; nil asks
	// the process.
	InEnv func(string) bool
	Facts DaemonFacts
}

// inEnv says whether the process environment sets the variable name.
func (s SettingsState) inEnv(name string) bool {
	if s.InEnv != nil {
		return s.InEnv(name)
	}
	return config.FromEnvironment(name)
}

// lockedWhy is why a setting can't be changed from the page, or "".
func (s SettingsState) lockedWhy(env string) string {
	switch {
	case s.EnvFile == "":
		return "This daemon has no env file"
	case env == "DISPLACER_CONFIG_DIR":
		return "The env file is in it: set it in the environment"
	case s.inEnv(env):
		return "Set in the daemon's environment, which wins over the file"
	}
	return ""
}

// Answer lays the settings out: each variable with what it runs with, its
// default, what the file says and whether a restart would change it.
func (s SettingsState) Answer() SettingsAnswer {
	running := varMap(config.Vars(s.Config))
	defaults := varMap(config.DefaultVars())
	next := map[string]string{}
	fileErr := s.FileError
	if fileErr == "" {
		if c, err := config.LoadWith(s.File); err != nil {
			fileErr = err.Error()
		} else {
			next = varMap(config.Vars(c))
		}
	}
	a := SettingsAnswer{Vars: []Setting{}, EnvFile: s.EnvFile, FileError: fileErr, Daemon: s.Facts}
	for _, d := range settingDefs {
		v := Setting{Env: d.env, Label: d.label, Desc: d.desc, Section: d.section, Group: d.group, Kind: d.kind,
			Options: d.options, Unit: d.unit, Value: running[d.env], Default: defaults[d.env], File: s.File[d.env],
			Source: SourceDefault, Restart: true, Secret: secretVar(d.env)}
		switch {
		case s.inEnv(d.env):
			v.Source = SourceEnvironment
		case v.File != "":
			v.Source = SourceFile
		}
		if v.Why = s.lockedWhy(d.env); v.Why != "" {
			v.ReadOnly = true
		}
		if n, ok := next[d.env]; ok && n != v.Value {
			v.Pending = true
		}
		if v.Secret {
			v.Value, v.Default, v.File = maskIf(v.Value), maskIf(v.Default), maskIf(v.File)
		}
		a.Vars = append(a.Vars, v)
	}
	return a
}

// Check works out what req would change in the env file (a variable set to
// "" is removed), or why it can't: every variable that can't take its
// value, and the daemon's own complaint about the file it would make.
func (s SettingsState) Check(req SettingsRequest) (changes map[string]string, bad []SettingError) {
	known := map[string]settingDef{}
	for _, d := range settingDefs {
		known[d.env] = d
	}
	want := map[string]string{}
	for k, v := range req.Set {
		want[k] = strings.TrimSpace(v)
	}
	for _, k := range req.Unset {
		want[k] = ""
	}
	changes = map[string]string{}
	for k, v := range want {
		switch _, ok := known[k]; {
		case !ok:
			bad = append(bad, SettingError{k, "not a setting this page changes"})
		case s.lockedWhy(k) != "":
			bad = append(bad, SettingError{k, s.lockedWhy(k)})
		case v != s.File[k]:
			changes[k] = v
		}
	}
	if len(bad) > 0 || len(changes) == 0 {
		return changes, bad
	}
	file := map[string]string{}
	for k, v := range s.File {
		file[k] = v
	}
	for k, v := range changes {
		if v == "" {
			delete(file, k)
		} else {
			file[k] = v
		}
	}
	_, err := config.LoadWith(file)
	bad = settingErrors(err, changes)
	return changes, bad
}

// settingErrors are the validation errors in err for the variables changed, or
// all of them when none is.
func settingErrors(err error, changed map[string]string) []SettingError {
	if err == nil {
		return nil
	}
	var all, mine []SettingError
	for _, e := range unwrapAll(err) {
		var ve config.ValidationError
		if !errors.As(e, &ve) {
			all = append(all, SettingError{Message: e.Error()})
			continue
		}
		all = append(all, SettingError{ve.Var, ve.Message})
		if _, ok := changed[ve.Var]; ok {
			mine = append(mine, SettingError{ve.Var, ve.Message})
		}
	}
	if len(mine) > 0 {
		all = mine
	}
	slices.SortFunc(all, func(a, b SettingError) int { return strings.Compare(a.Var, b.Var) })
	return all
}

// unwrapAll is the errors err joins, or err itself.
func unwrapAll(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return j.Unwrap()
	}
	return []error{err}
}

// settingsFacts is what a daemon says about itself.
func settingsFacts(c config.Config, node string, pid int, started time.Time) DaemonFacts {
	return DaemonFacts{Version: version.Version, Commit: version.Commit, Built: version.BuildDate, PID: pid, Started: started,
		Node: node, Dir: c.Dir, Socket: c.SocketPath(), Log: c.DaemonLogPath(), Docker: c.Docker.Host, Router: c.Daemon.RouterListen}
}

// settingsRoutes serves GET and PUT /app/v1/settings. A PUT writes
// nothing unless every variable can take its value.
func settingsRoutes(mux *http.ServeMux, b Backend) {
	get(mux, "/app/v1/settings", func(*http.Request) (any, error) { return b.Settings().Answer(), nil })
	mux.HandleFunc("PUT /app/v1/settings", func(w http.ResponseWriter, r *http.Request) {
		var req SettingsRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, nil, err)
			return
		}
		st := b.Settings()
		if st.EnvFile == "" {
			writeJSON(w, nil, errors.New("this daemon has no env file to write"))
			return
		}
		changes, bad := st.Check(req)
		res := SettingsResult{Saved: []string{}, Errors: bad}
		if len(bad) == 0 && len(changes) > 0 {
			if err := b.WriteSettings(changes); err != nil {
				writeJSON(w, nil, err)
				return
			}
			for k := range changes {
				res.Saved = append(res.Saved, k)
			}
			slices.Sort(res.Saved)
		}
		res.Settings = b.Settings().Answer()
		writeJSON(w, res, nil)
	})
}
