package compose

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Database engines and modes for x-displacer.database.
const (
	EnginePostgres = "postgres"

	// ModeCopy starts an overlay's database as a copy of the base's.
	ModeCopy = "copy"
	// ModeFresh starts it empty; the app's migrations or seed fill it.
	ModeFresh = "fresh"
	// ModeShared gives overlays the base's database itself.
	ModeShared = "shared"
)

// ForkNever is x-displacer.fork: never, a service displacer doesn't
// suggest forking.
const ForkNever = "never"

// DefaultDatabaseEnv are the variables that name a database, rewritten in
// an overlay's forked services to its own database. A value equal to the
// base's database name is replaced; a postgres:// URL gets a new path.
var DefaultDatabaseEnv = []string{"POSTGRES_DB", "PGDATABASE", "DATABASE_URL", "DB_NAME"}

// Database is a database service's x-displacer.database: the database on
// the server that each overlay gets its own copy of.
type Database struct {
	Engine   string   // postgres
	Name     string   // the base's database
	Mode     string   // copy, fresh or shared
	User     string   // the role that owns it and runs displacer's SQL
	Password string   // for clients' URLs; displacer's own SQL runs inside the container
	Env      []string // variables naming the database, DefaultDatabaseEnv plus the file's
}

// databaseExt is x-displacer.database as written in the file.
type databaseExt struct {
	Engine   string   `mapstructure:"engine"`
	Name     string   `mapstructure:"name"`
	Mode     string   `mapstructure:"mode"`
	User     string   `mapstructure:"user"`
	Password string   `mapstructure:"password"`
	Env      []string `mapstructure:"env"`
}

// database converts x-displacer.database, defaulting from the service's
// environment the way the postgres image does: POSTGRES_USER (else
// postgres), POSTGRES_DB (else the user), POSTGRES_PASSWORD.
func database(e *databaseExt, s *Service) (*Database, error) {
	if e == nil {
		return nil, nil
	}
	d := &Database{Engine: e.Engine, Name: e.Name, Mode: e.Mode, User: e.User, Password: e.Password}
	if d.Engine == "" {
		d.Engine = EnginePostgres
	}
	if d.Engine != EnginePostgres {
		return nil, fmt.Errorf("x-displacer.database.engine %q is not supported (postgres is)", d.Engine)
	}
	switch d.Mode {
	case "":
		d.Mode = ModeCopy
	case ModeCopy, ModeFresh, ModeShared:
	default:
		return nil, fmt.Errorf("x-displacer.database.mode must be copy, fresh or shared, got %q", d.Mode)
	}
	if d.User == "" {
		d.User = s.EnvValue("POSTGRES_USER")
	}
	if d.User == "" {
		d.User = "postgres"
	}
	if d.Name == "" {
		d.Name = s.EnvValue("POSTGRES_DB")
	}
	if d.Name == "" {
		d.Name = d.User
	}
	if d.Password == "" {
		d.Password = s.EnvValue("POSTGRES_PASSWORD")
	}
	d.Env = append([]string(nil), DefaultDatabaseEnv...)
	for _, v := range e.Env {
		if !slices.Contains(d.Env, v) {
			d.Env = append(d.Env, v)
		}
	}
	return d, nil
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
