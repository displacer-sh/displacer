package team

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"displacer.sh/displacer/internal/statefile"
)

// SharedFile is the name of the store's file in the agent's state
// directory.
const SharedFile = "shared.json"

// ValidName reports whether s can name a team here: lowercase letters,
// digits and dashes, starting with a letter, at most 32 bytes. It becomes
// part of container names.
func ValidName(s string) bool {
	if s == "" || len(s) > 32 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

// Slug is how a team is named here: its name lowercased if that's a
// [ValidName], else the first 12 hex digits of its ID. It's "" for no
// team (an empty id).
func Slug(id, name string) string {
	if id == "" {
		return ""
	}
	if n := strings.ToLower(name); ValidName(n) {
		return n
	}
	return id[:min(12, len(id))]
}

// Store is the agent's own record of shared servers, team bases and
// their bindings (shared.json). It's safe for concurrent use. Every method
// that changes it writes the file before it returns, and the values it
// returns are copies the caller may keep.
type Store struct {
	dir  string
	team func() string
	mu   sync.Mutex
	s    shared
}

// shared is shared.json. Servers are by Key.String(), Bindings map
// "<scoped project>/<service>" to a server's Key.String(), Bases are by
// BaseKey, and BaseBindings map a scoped project to the BaseKey of the
// team base it's joined to.
type shared struct {
	Servers      map[string]*Server `json:"servers"`
	Bindings     map[string]string  `json:"bindings"`
	Bases        map[string]*Base   `json:"bases,omitempty"`
	BaseBindings map[string]string  `json:"baseBindings,omitempty"`
}

// Server is one shared server.
type Server struct {
	// Key names the server.
	Key Key `json:"key"`
	// Database is the compose file's database name. Each member's own
	// database is <Database>__<owner>. It's from the member who first
	// used the server, or the team base's compose file.
	Database string `json:"database"`
	// User is the server's superuser name, from the same place.
	User string `json:"user"`
	// Superuser is the server's superuser password. It's made here and
	// never sent to anyone.
	Superuser string `json:"superuser"`
	// Base is set for a team base's database server, which holds the
	// default branch's database (Database) rather than members' own.
	Base bool `json:"base,omitempty"`
	// Members are the owners with a role on the server, by owner ID.
	Members map[string]*Member `json:"members"`
}

// Member is one owner's role on a shared server.
type Member struct {
	// Password is the role's password, made by the agent.
	Password string `json:"password"`
}

// Key names a shared server: the team, and the compose project and
// service that define it.
type Key struct {
	Team    string `json:"team"`
	Project string `json:"project"`
	Service string `json:"service"`
}

// String is k as "<team>/<project>/<service>", the form shared.json keys
// servers by.
func (k Key) String() string { return k.Team + "/" + k.Project + "/" + k.Service }

// Open loads the agent's store from dir. A missing file is an empty
// store. team returns the machine's team as a [Slug], or "" while it's in
// none. It's asked each time because the machine can join a team after
// the store opens. A nil team means none.
func Open(dir string, team func() string) (*Store, error) {
	if team == nil {
		team = func() string { return "" }
	}
	st := &Store{dir: dir, team: team}
	if err := readJSON(filepath.Join(dir, SharedFile), &st.s); err != nil {
		return nil, err
	}
	if st.s.Servers == nil {
		st.s.Servers = map[string]*Server{}
	}
	if st.s.Bindings == nil {
		st.s.Bindings = map[string]string{}
	}
	if st.s.Bases == nil {
		st.s.Bases = map[string]*Base{}
	}
	if st.s.BaseBindings == nil {
		st.s.BaseBindings = map[string]string{}
	}
	return st, nil
}

// TeamOf is owner's team here: the machine's, for any person it admits.
// It's "" for no owner or no team.
func (st *Store) TeamOf(owner string) string {
	if owner == "" {
		return ""
	}
	return st.team()
}

// Bind binds owner's scoped project and service to the shared server k,
// creating its record (with a new superuser password, database and user
// as given) and owner's role (with a new password) the first time. It
// returns copies of both.
func (st *Store) Bind(k Key, owner, scoped, database, user string) (Server, Member, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	srv := st.s.Servers[k.String()]
	if srv == nil {
		srv = &Server{Key: k, Database: database, User: user, Superuser: rand.Text(), Members: map[string]*Member{}}
		st.s.Servers[k.String()] = srv
	}
	m := srv.Members[owner]
	if m == nil {
		m = &Member{Password: rand.Text()}
		srv.Members[owner] = m
	}
	st.s.Bindings[scoped+"/"+k.Service] = k.String()
	return *srv, *m, st.save()
}

// Server is the record of shared server k, if there is one.
func (st *Store) Server(k Key) (Server, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if srv := st.s.Servers[k.String()]; srv != nil {
		return *srv, true
	}
	return Server{}, false
}

// Bound is the shared server scoped project's service is bound to, and
// false if it's bound to none.
func (st *Store) Bound(scoped, service string) (Server, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	srv := st.s.Servers[st.s.Bindings[scoped+"/"+service]]
	if srv == nil {
		return Server{}, false
	}
	return *srv, true
}

// BoundServices is the shared servers scoped project's services are bound
// to, by service.
func (st *Store) BoundServices(scoped string) map[string]Server {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := map[string]Server{}
	for b, k := range st.s.Bindings {
		p, svc, ok := cutLast(b, "/")
		if ok && p == scoped && st.s.Servers[k] != nil {
			out[svc] = *st.s.Servers[k]
		}
	}
	return out
}

// Unbind removes scoped project's binding for service. It returns the
// server it was bound to and how many bindings that server has left, so
// the caller can stop it at none. It returns false, and changes nothing,
// if there was no such binding.
func (st *Store) Unbind(scoped, service string) (Server, int, bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	b := scoped + "/" + service
	k, ok := st.s.Bindings[b]
	if !ok {
		return Server{}, 0, false, nil
	}
	delete(st.s.Bindings, b)
	left := 0
	for _, other := range st.s.Bindings {
		if other == k {
			left++
		}
	}
	var srv Server
	if s := st.s.Servers[k]; s != nil {
		srv = *s
	}
	return srv, left, true, st.save()
}

// Users lists the scoped projects bound to server k.
func (st *Store) Users(k Key) []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []string
	for b, v := range st.s.Bindings {
		if v == k.String() {
			p, _, _ := cutLast(b, "/")
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// cutLast cuts s around the last sep.
func cutLast(s, sep string) (string, string, bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// save writes shared.json; st.mu is held.
func (st *Store) save() error {
	return writeJSON(filepath.Join(st.dir, SharedFile), st.s)
}

// readJSON reads a state file into v. A missing file leaves v as it is.
func readJSON(path string, v any) error {
	_, err := statefile.V1.Load(path, v)
	return err
}

// writeJSON replaces path atomically, readable only by its owner because
// it holds passwords.
func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return statefile.V1.Save(path, v, 0o600)
}
