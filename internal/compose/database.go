package compose

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/engines"
)

// Database engines and modes for x-displacer.database.
const (
	EnginePostgres = "postgres"

	// ModeCopy starts an overlay's database as a copy of the base's.
	ModeCopy = datastore.ModeCopy
	// ModeFresh starts it empty; the app's migrations or seed fill it.
	ModeFresh = datastore.ModeFresh
	// ModeShared gives overlays the base's database itself.
	ModeShared = datastore.ModeShared
)

// ForkNever is x-displacer.fork: never, a service displacer doesn't
// suggest forking.
const ForkNever = "never"

// DefaultDatabaseEnv are the variables that name a Postgres database,
// rewritten in an overlay's forked services to its own database. A value
// equal to the base's database name is replaced; a postgres:// URL gets a
// new path. Other engines name their own (datastore.Info.Env).
var DefaultDatabaseEnv = []string{"POSTGRES_DB", "PGDATABASE", "DATABASE_URL", "DB_NAME"}

// Database is a database service's x-displacer.database: the database on
// the server that each overlay gets its own copy of.
type Database struct {
	Engine   string   // an engine in internal/datastore/engines: postgres, mysql…
	Name     string   // the base's database
	Mode     string   // copy, fresh or shared
	User     string   // the role that owns it and runs displacer's SQL
	Password string   // for clients' URLs; displacer's own SQL runs inside the container
	Env      []string // variables naming the database: the engine's plus the file's
	// Options are x-displacer.database.options, for the engine.
	Options map[string]string
	// ext is what the file said, kept until resolveDatabases fills the rest.
	ext *databaseExt
}

// Config is d as its engine's Admin sees it.
func (d *Database) Config() datastore.Config {
	return datastore.Config{Name: d.Name, User: d.User, Password: d.Password, Options: d.Options}
}

// Store is d's engine. Every Database a Project holds has one.
func (d *Database) Store() datastore.Engine {
	e, ok := engines.Named(d.Engine)
	if !ok {
		e, _ = engines.Named(engines.Default)
	}
	return e
}

// databaseExt is x-displacer.database as written in the file.
type databaseExt struct {
	Engine   string            `mapstructure:"engine"`
	Name     string            `mapstructure:"name"`
	Mode     string            `mapstructure:"mode"`
	User     string            `mapstructure:"user"`
	Password string            `mapstructure:"password"`
	Env      []string          `mapstructure:"env"`
	Options  map[string]string `mapstructure:"options"`
}

// database converts x-displacer.database: the engine (the file's, else
// the one whose images include the service's, else Postgres) and the mode.
// The rest waits for resolveDatabases, which can see the services that use
// it.
func database(e *databaseExt, s *Service) (*Database, error) {
	if e == nil {
		return nil, nil
	}
	d := &Database{Engine: e.Engine, Mode: e.Mode, ext: e}
	var eng datastore.Engine
	switch {
	case d.Engine != "":
		var ok bool
		if eng, ok = engines.Named(d.Engine); !ok {
			return nil, fmt.Errorf("x-displacer.database.engine %q is not supported (%s are)", d.Engine, engines.Names())
		}
	default:
		var ok bool
		if eng, ok = engines.ForImage(s.Image); !ok {
			eng, _ = engines.Named(engines.Default)
		}
		d.Engine = eng.Info().Name
	}
	info := eng.Info()
	switch {
	case d.Mode == "":
		d.Mode = info.Modes[0]
	case d.Mode != ModeCopy && d.Mode != ModeFresh && d.Mode != ModeShared:
		return nil, fmt.Errorf("x-displacer.database.mode must be copy, fresh or shared, got %q", d.Mode)
	case !info.Can(d.Mode):
		return nil, fmt.Errorf("x-displacer.database.mode %s: %s can't start a %s that way; use %s or shared", d.Mode, info.Title, info.Unit, strings.Join(info.Modes, ", "))
	}
	return d, nil
}

// resolveDatabases fills each database's name, user, password and
// variables: the file's, else what its engine reads from the server's
// environment and the environments of the services that use it.
func resolveDatabases(p *Project) error {
	for _, n := range p.SortedNames() {
		s := p.Services[n]
		d := s.Database
		if d == nil || d.ext == nil {
			continue
		}
		e := d.ext
		users := p.DatabaseUsers(n)
		clients := func(key string) string {
			for _, u := range users {
				if v := p.Services[u].EnvValue(key); v != "" {
					return v
				}
			}
			return ""
		}
		info := d.Store().Info()
		def := d.Store().Defaults(s.EnvValue, clients)
		d.Name, d.User, d.Password = first(e.Name, def.Name), first(e.User, def.User), first(e.Password, def.Password)
		d.Options = def.Options
		if len(e.Options) > 0 {
			d.Options = map[string]string{}
			for k, v := range def.Options {
				d.Options[k] = v
			}
			for k, v := range e.Options {
				d.Options[k] = v
			}
		}
		if d.Name == "" {
			return fmt.Errorf("service %s: x-displacer.database.name: nothing in the environment names its %s; set name", n, info.Unit)
		}
		d.Env = append([]string(nil), info.Env...)
		for _, v := range e.Env {
			if !slices.Contains(d.Env, v) {
				d.Env = append(d.Env, v)
			}
		}
		d.ext = nil
	}
	return nil
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// EnvValue is the value of the environment variable key, or "".
func (s *Service) EnvValue(key string) string {
	for _, kv := range s.Env {
		if k, v, _ := strings.Cut(kv, "="); k == key {
			return v
		}
	}
	return ""
}

// Databases lists the services that declare a database, sorted.
func (p *Project) Databases() []string {
	var out []string
	for _, n := range p.SortedNames() {
		if p.Services[n].Database != nil {
			out = append(out, n)
		}
	}
	return out
}

// UsesDatabase reports whether svc uses the database service db: it
// depends on db, or an environment value names db's host and one of its
// ports ("db:5432", as in a URL). db itself doesn't count.
func (p *Project) UsesDatabase(svc, db string) bool {
	s, d := p.Services[svc], p.Services[db]
	if s == nil || d == nil || svc == db {
		return false
	}
	if slices.Contains(s.DependsOn, db) {
		return true
	}
	for _, kv := range s.Env {
		_, v, _ := strings.Cut(kv, "=")
		for _, port := range d.Ports {
			if hostPortIn(v, db+":"+strconv.Itoa(port)) {
				return true
			}
		}
	}
	return false
}

// hostPortIn reports whether hp occurs in v as a whole host:port, not
// inside a longer name ("mydb:5432") or port ("db:54321").
func hostPortIn(v, hp string) bool {
	for i := strings.Index(v, hp); i >= 0; {
		end := i + len(hp)
		before := i == 0 || !isNameByte(v[i-1])
		after := end == len(v) || v[end] < '0' || v[end] > '9'
		if before && after {
			return true
		}
		j := strings.Index(v[i+1:], hp)
		if j < 0 {
			break
		}
		i += 1 + j
	}
	return false
}

// isNameByte reports whether b can be part of a hostname.
func isNameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' || b == '_' || b == '.'
}

// DatabaseUsers lists the services that use the database service db, sorted.
func (p *Project) DatabaseUsers(db string) []string {
	var out []string
	for _, n := range p.SortedNames() {
		if p.UsesDatabase(n, db) {
			out = append(out, n)
		}
	}
	return out
}
