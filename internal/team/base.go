package team

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// Base is one team base, as the agent last applied it.
type Base struct {
	// Team is the team's Slug.
	Team string `json:"team"`
	// Repo is the repository the base is checked out from.
	Repo string `json:"repo"`
	// Project is the compose project's name in the checkout.
	Project string `json:"project"`
	// ID is what the base runs as here: BaseID(Team, Project).
	ID string `json:"id"`
	// SHA is the commit running.
	SHA string `json:"sha"`
	// Services are the base's services.
	Services []string `json:"services"`
	// Databases are the services that are database servers members get a
	// role on, with their shared server's Key.
	Databases map[string]Key `json:"databases,omitempty"`
	// Updated is when the agent last applied the base.
	Updated time.Time `json:"updated"`
	// Error is why the last update failed, or "" if it didn't.
	Error string `json:"error,omitempty"`
	// Migrated is the commit whose migrations last ran on the base's
	// databases.
	Migrated string `json:"migrated,omitempty"`
}

// BaseKey names a team base by team and compose project, as
// "<team>/<project>".
func BaseKey(team, project string) string { return team + "/" + project }

// BaseID is what a team base runs as on the agent:
// "team-<team>.<project>". Owners' projects start with a 12-digit owner
// ID, so no owner's project can have this name.
func BaseID(team, project string) string { return "team-" + team + "." + project }

// PutBase records a team base as applied, replacing any earlier record
// of the same team and project.
func (st *Store) PutBase(b Base) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	b.Services = slices.Clone(b.Services)
	b.Databases = maps.Clone(b.Databases)
	st.s.Bases[BaseKey(b.Team, b.Project)] = &b
	return st.save()
}

// Bases lists the team bases here, by ID.
func (st *Store) Bases() []Base {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make([]Base, 0, len(st.s.Bases))
	for _, b := range st.s.Bases {
		out = append(out, *b)
	}
	slices.SortFunc(out, func(a, b Base) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// FindBase is team's base for repo (case doesn't matter), else the one
// whose compose project is project, and false if there's neither.
func (st *Store) FindBase(team, repo, project string) (Base, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	var byName *Base
	for _, b := range st.s.Bases {
		if b.Team != team {
			continue
		}
		if repo != "" && strings.EqualFold(b.Repo, repo) {
			return *b, true
		}
		if b.Project == project {
			byName = b
		}
	}
	if byName != nil {
		return *byName, true
	}
	return Base{}, false
}

// BindBase joins the scoped project ("<owner>.<project>") to the team
// base b.
func (st *Store) BindBase(scoped string, b Base) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.s.BaseBindings[scoped] = BaseKey(b.Team, b.Project)
	return st.save()
}

// UnbindBase takes the scoped project out of its team base, reporting
// whether it was joined to one.
func (st *Store) UnbindBase(scoped string) (bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if _, ok := st.s.BaseBindings[scoped]; !ok {
		return false, nil
	}
	delete(st.s.BaseBindings, scoped)
	return true, st.save()
}

// BoundBase is the team base the scoped project is joined to. It's
// reported only while the base's team is still the machine's.
func (st *Store) BoundBase(scoped string) (Base, bool) {
	t := st.team()
	st.mu.Lock()
	defer st.mu.Unlock()
	b := st.s.Bases[st.s.BaseBindings[scoped]]
	if b == nil || t == "" || b.Team != t {
		return Base{}, false
	}
	return *b, true
}

// BaseBindingsOf lists owner's projects joined to a team base.
func (st *Store) BaseBindingsOf(owner string) []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []string
	for scoped := range st.s.BaseBindings {
		if strings.HasPrefix(scoped, owner+".") {
			out = append(out, scoped)
		}
	}
	slices.Sort(out)
	return out
}

// PutServer records a team base's database server k, with its database
// and superuser names, and returns it. superuser is the superuser
// password for a new record. An existing record keeps its own, and its
// members' roles, across updates.
func (st *Store) PutServer(k Key, database, user, superuser string) (Server, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	srv := st.s.Servers[k.String()]
	if srv == nil {
		srv = &Server{Key: k, Superuser: superuser, Members: map[string]*Member{}}
		st.s.Servers[k.String()] = srv
	}
	srv.Database, srv.User, srv.Base = database, user, true
	return *srv, st.save()
}

// MemberOn gives owner a role on server k and returns it. password is
// used only the first time; later calls return the role as it is. It
// returns false if there's no server k.
func (st *Store) MemberOn(k Key, owner, password string) (Member, bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	srv := st.s.Servers[k.String()]
	if srv == nil {
		return Member{}, false, nil
	}
	m := srv.Members[owner]
	if m == nil {
		m = &Member{Password: password}
		srv.Members[owner] = m
	}
	return *m, true, st.save()
}

// ServersOf lists the servers owner has a role on.
func (st *Store) ServersOf(owner string) []Server {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []Server
	for _, srv := range st.s.Servers {
		if srv.Members[owner] != nil {
			out = append(out, *srv)
		}
	}
	return out
}

// BindingsOf lists owner's shared-server bindings: "<scoped>/<service>".
func (st *Store) BindingsOf(owner string) []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []string
	for b := range st.s.Bindings {
		if strings.HasPrefix(b, owner+".") {
			out = append(out, b)
		}
	}
	slices.Sort(out)
	return out
}

// DeleteBase forgets a team base, and every project joined to it.
func (st *Store) DeleteBase(team, project string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	k := BaseKey(team, project)
	delete(st.s.Bases, k)
	for scoped, b := range st.s.BaseBindings {
		if b == k {
			delete(st.s.BaseBindings, scoped)
		}
	}
	return st.save()
}
