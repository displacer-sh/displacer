package daemon

import (
	"time"

	"displacer.sh/displacer/internal/maplayout"
	"displacer.sh/displacer/internal/marks"
)

// MapExtra is what the daemon can't tell the Map yet: the round trip
// between machines, links between two servers, which servers are a team's,
// where the hub runs, and calls a status doesn't list. The demo fakes it
// (Backend.MapExtra); the daemon gives none, and the Map leaves them out.
type MapExtra struct {
	Latency   map[[2]string]float64 `tstype:"{ [pair: string]: number }"` // ms, by the two machines' names, sorted
	Links     []maplayout.Link      // between two servers
	Team      map[string]bool       // a team's servers
	HubOn     string                // the machine the hub runs on
	DependsOn map[string][]string   // service -> what it calls, when its status says nothing
}

// MapDecor is the page's side of the map: everything but the geometry.
type MapDecor struct {
	ID         string                  `json:"id"`
	Project    string                  `json:"project"`
	Hosts      map[string]MapHost      `json:"hosts"`
	Containers map[string]MapContainer `json:"containers"`
	Worktrees  []MapWorktree           `json:"worktrees"`
	Idle       int                     `json:"idle"`            // worktrees not up
	Stale      int                     `json:"stale,omitempty"` // worktrees up but stale (MapWorktree.Stale)
	Lines      map[string][][2]string  `json:"lines"`
	Hub        *MapHub                 `json:"hub,omitempty"`
	Alone      bool                    `json:"alone,omitempty"` // no servers: the invite
	// Home is which way the project's offline switch goes now (mapHome):
	// "offline" when some of it runs on other machines, "online" when
	// some of it came home with `displacer offline`, "" when neither.
	Home string `json:"home,omitempty"`
}

// MapHost is a machine as the map names it: Icon its glyph (mac, servers,
// hub) and Mark its host's vendor mark key. Link is how This Mac reaches
// it (for a machine not on the map).
type MapHost struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Kind  string    `json:"kind"`
	Icon  string    `json:"icon"`
	Mark  string    `json:"mark"`
	Local bool      `json:"local,omitempty"`
	Down  bool      `json:"down,omitempty"`
	Why   string    `json:"why,omitempty"`
	Since time.Time `json:"since,omitzero"` // down since
	Link  string    `json:"link,omitempty"`
}

// MapContainer is one container: Instance is the instance that runs it
// (where its actions go), WT its worktree key.
type MapContainer struct {
	ID       string     `json:"id"`
	Service  string     `json:"service"`
	Instance string     `json:"instance"`
	WT       string     `json:"wt"`
	Host     string     `json:"host"`
	Image    string     `json:"image,omitempty"`
	Port     string     `json:"port,omitempty"`
	State    string     `json:"state"`
	Status   string     `json:"status,omitempty"`
	OK       bool       `json:"ok"`
	Busy     string     `json:"busy,omitempty"`
	Mark     marks.Mark `json:"mark"`
	Fixed    string     `json:"fixed,omitempty"` // why it can't move: a team's base or shared server, or bind mounts
	// URL is the service through the host router (http://svc.project.localhost:7480),
	// Addrs where this machine reaches its ports: they stay put when it moves.
	URL   string    `json:"url,omitempty"`
	Addrs []MapAddr `json:"addrs,omitempty"`
	DBs   []MapDB   `json:"dbs,omitempty"` // the databases worktrees keep on it, if it is a database server
}

// MapAddr is one of a service's ports and where this machine reaches it.
type MapAddr struct {
	Addr string `json:"addr"` // 127.0.0.1:4322
	Port int    `json:"port"` // the container's port
}

// MapDB is the database an instance keeps on a database server's
// container: its name, how it was made (copy, empty, the base's, a team's
// shared server) and its state.
type MapDB struct {
	Branch string `json:"branch"` // whose: main or a worktree's branch
	Name   string `json:"name"`
	Engine string `json:"engine,omitempty"`
	Mode   string `json:"mode,omitempty"`
	State  string `json:"state,omitempty"`
	Base   string `json:"base,omitempty"` // the base's, in a worktree
	Team   string `json:"team,omitempty"` // whose shared server
}

// MapWorktree is a row of the worktree column. Uses are the containers it
// runs on: its own and the base's it reaches.
type MapWorktree struct {
	Key      string    `json:"key"`
	Instance string    `json:"instance"`
	Branch   string    `json:"branch"`
	Hue      string    `json:"hue"`
	Main     bool      `json:"main,omitempty"`
	Own      int       `json:"own"`
	Borrowed int       `json:"borrowed"`
	Agent    *MapAgent `json:"agent,omitempty"`
	Live     bool      `json:"live,omitempty"`
	Problem  string    `json:"problem,omitempty"`
	Marks    []string  `json:"marks,omitempty"` // main: its machines' host mark keys
	Dir      string    `json:"dir,omitempty"`   // where its checkout is
	Uses     []string  `json:"uses"`
	Sync     int       `json:"sync,omitempty"` // what `displacer sync` would fork or redeploy (a worktree)
	// Stale: nobody seems to be working in it (staleOf), so the list
	// leaves it out until asked. StaleReason says why, for a person.
	Stale       bool   `json:"stale,omitempty"`
	StaleReason string `json:"staleReason,omitempty"`
}

// MapAgent is the coding agent at work in a worktree: Slug its maker's
// mark ("" for the agent glyph) and Name what it is.
type MapAgent struct {
	Slug string `json:"slug,omitempty"`
	Name string `json:"name"`
}

// MapHub is the team's hub.
type MapHub struct {
	Name string `json:"name"`
	Addr string `json:"addr,omitempty"`
	On   string `json:"on,omitempty"`
	Up   bool   `json:"up"`
}
