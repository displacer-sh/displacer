package defaults

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"

	"go.yaml.in/yaml/v4"
)

// FileName is the committed defaults file, beside the compose file.
const FileName = ".displacer.yaml"

// Placements as written in the file; any other value is a role.
const (
	Local  = "local"
	Remote = "remote"
)

// How strongly a service wants a place (`prefer:`), for displacer's advice:
// PreferRemote: advise moving it off this machine whenever it runs here;
// PreferLocal: never advise moving it off (it needs this machine);
// PreferEither (the default): only data stores, and anything when this
// machine is short of memory.
const (
	PreferRemote = "remote"
	PreferLocal  = "local"
	PreferEither = "either"
)

// ShareTeam is a service's `share: team`: on an agent where this person is
// on a team, it uses the team's server instead of running their own.
const ShareTeam = "team"

// File is .displacer.yaml. An entry is a placement (`db: remote`) or a
// mapping with one (`db: {on: remote, share: team}`).
type File struct {
	// Services maps a compose service to local, remote or a role.
	Services map[string]string
	// Share maps a service to how it is shared: ShareTeam, or absent.
	Share map[string]string
	// Prefer maps a service to PreferRemote, PreferLocal or PreferEither.
	Prefer map[string]string
	// Environment is the team environment the project's services run
	// with on team machines (`environment: dev`); Environments overrides
	// it per service.
	Environment  string
	Environments map[string]string
}

// entry is one service's mapping form.
type entry struct {
	On          string `yaml:"on"`
	Share       string `yaml:"share"`
	Prefer      string `yaml:"prefer"`
	Environment string `yaml:"environment"`
}

// UnmarshalYAML reads services: entries in either form.
func (f *File) UnmarshalYAML(n *yaml.Node) error {
	var raw struct {
		Services    map[string]yaml.Node `yaml:"services"`
		Environment string               `yaml:"environment"`
	}
	if err := n.Load(&raw, yaml.WithKnownFields(true)); err != nil {
		return err
	}
	if raw.Environment != "" && !validEnv(raw.Environment) {
		return fmt.Errorf("environment: %q is not an environment name", raw.Environment)
	}
	f.Environment = raw.Environment
	f.Services, f.Share, f.Prefer, f.Environments = map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
	for svc, v := range raw.Services {
		if v.Kind == yaml.ScalarNode {
			f.Services[svc] = v.Value
			continue
		}
		var e entry
		if err := v.Load(&e, yaml.WithKnownFields(true)); err != nil {
			return fmt.Errorf("services.%s: %w", svc, err)
		}
		if e.Share != "" && e.Share != ShareTeam {
			return fmt.Errorf("services.%s.share: want %s, got %q", svc, ShareTeam, e.Share)
		}
		switch e.Prefer {
		case "", PreferRemote, PreferLocal, PreferEither:
		default:
			return fmt.Errorf("services.%s.prefer: want remote, local or either, got %q", svc, e.Prefer)
		}
		if e.Environment != "" && !validEnv(e.Environment) {
			return fmt.Errorf("services.%s.environment: %q is not an environment name", svc, e.Environment)
		}
		if e.Environment != "" {
			f.Environments[svc] = e.Environment
		}
		f.Services[svc] = e.On
		if e.Share != "" {
			f.Share[svc] = e.Share
		}
		if e.Prefer != "" {
			f.Prefer[svc] = e.Prefer
		}
	}
	return nil
}

// Preference is svc's prefer:, PreferEither when unset.
func (f *File) Preference(svc string) string {
	if f == nil || f.Prefer[svc] == "" {
		return PreferEither
	}
	return f.Prefer[svc]
}

// EnvironmentOf is the team environment svc runs with on a team machine:
// its own environment:, else the project's, else "".
func (f *File) EnvironmentOf(svc string) string {
	if f == nil {
		return ""
	}
	if e := f.Environments[svc]; e != "" {
		return e
	}
	return f.Environment
}

// validEnv reports whether s is an environment name as teams name them: lowercase letters,
// digits, dots, dashes and underscores.
func validEnv(s string) bool {
	if s == "" || len(s) > 63 {
		return false
	}
	for i, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || i > 0 && (r == '.' || r == '_' || r == '-')
		if !ok {
			return false
		}
	}
	return true
}

// Shared reports whether svc is marked share: team.
func (f *File) Shared(svc string) bool { return f != nil && f.Share[svc] == ShareTeam }

// Load reads the defaults file in dir. A missing file is (nil, nil).
func Load(dir string) (*File, error) {
	b, err := os.ReadFile(Path(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", FileName, err)
	}
	return Parse(b)
}

// Parse decodes and checks a defaults file.
func Parse(b []byte) (*File, error) {
	var f File
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", FileName, err)
	}
	if f.Services == nil {
		f.Services = map[string]string{}
	}
	if f.Share == nil {
		f.Share = map[string]string{}
	}
	if f.Prefer == nil {
		f.Prefer = map[string]string{}
	}
	for svc, pl := range f.Services {
		if !ValidName(pl) {
			return nil, fmt.Errorf("%s: services.%s: want local, remote or a role name (lowercase letters, digits, dashes), got %q", FileName, svc, pl)
		}
	}
	return &f, nil
}

// header explains the file to whoever opens it in the repository.
const header = `# Where each service of this project runs by default (displacer).
# Commit this file. Placements name roles, not machines:
#   local   this machine
#   remote  your default server (the team's only machine, or ` + "`displacer up --remote MACHINE`" + `)
#   other   a role: map it to one of your servers with ` + "`displacer role NAME AGENT`" + `
# A mapping adds options: db: {on: remote, share: team, prefer: remote}. prefer
# (remote, local or either) is how hard displacer's advice pushes it off this machine.
# ` + "`displacer shift`" + ` (saved in .displacer/, not committed) wins over this file; ` + "`shift --save`" + ` writes here.
# In a git worktree, entries that differ from the base checkout's file place that worktree's forks.
`

// Write writes f to dir's defaults file, services in name order.
func Write(dir string, f *File) error {
	names := make([]string, 0, len(f.Services))
	for n := range f.Services {
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	buf.WriteString(header)
	if f.Environment != "" {
		buf.WriteString("environment: " + f.Environment + "\n")
	}
	buf.WriteString("services:\n")
	for _, n := range names {
		var val any = f.Services[n]
		if f.Share[n] != "" || f.Prefer[n] != "" || f.Environments[n] != "" {
			m := map[string]string{"on": f.Services[n]}
			if s := f.Share[n]; s != "" {
				m["share"] = s
			}
			if p := f.Prefer[n]; p != "" {
				m["prefer"] = p
			}
			if e := f.Environments[n]; e != "" {
				m["environment"] = e
			}
			val = m
		}
		v, err := yaml.Marshal(map[string]any{n: val})
		if err != nil {
			return fmt.Errorf("%s: services.%s: %w", FileName, n, err)
		}
		buf.WriteString("  ")
		buf.Write(v)
	}
	return os.WriteFile(Path(dir), buf.Bytes(), 0o644)
}

// ValidName is local, remote or a role: lowercase letters, digits, dashes.
func ValidName(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return s != ""
}
