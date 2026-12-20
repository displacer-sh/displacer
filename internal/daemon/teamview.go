package daemon

import (
	"net/http"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/agentsetup"
	"displacer.sh/displacer/internal/device"
)

// What the app's Team and Account pages read: GET /v1/team answers the
// summary the CLI reads, and the people, the join waiting and who is
// waiting for approval beside it. The coding agents' setup is
// /v1/projects/{name}/agents.

// Member is a person in the team.
type Member struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Identity string `json:"identity"`
	Role     string `json:"role"`
	Devices  int    `json:"devices"`
	Admin    bool   `json:"admin"`
	// You: this laptop's person.
	You bool `json:"you,omitempty"`
}

// TeamView is GET /v1/team: the team's Summary, and what the pages add.
type TeamView struct {
	device.Summary `tstype:",extends"`
	InTeam         bool `json:"inTeam"`
	// Personal: working solo, on this daemon's own control plane (or in no
	// team). The app shows no team then.
	Personal bool     `json:"personal"`
	Members  []Member `json:"members"`
	// Joining is the join waiting for an admin's approval, if any.
	Joining *TeamJoining `json:"joining,omitempty"`
	// Waiting is how many devices and machines wait for this admin's
	// approval; 0 for someone who isn't one.
	Waiting int `json:"waiting"`
	// ControlAt is where the team's control plane runs: "this Mac" when it
	// is the daemon's own.
	ControlAt string `json:"controlAt,omitempty"`
	// Teams: this build joins a team and shares one on a control plane.
	// An open build doesn't, and the app offers neither.
	Teams bool `json:"teams"`
}

// TeamJoining is a join waiting for approval: the words to read to the admin.
type TeamJoining struct {
	Team    string   `json:"team"`
	Words   []string `json:"words"`
	Control string   `json:"control"`
}

// teamView makes the answer of GET /v1/team from the summary and detail.
func teamView(sum device.Summary, d TeamDetail) TeamView {
	v := TeamView{Summary: sum, InTeam: d.InTeam, Personal: d.Personal || !d.InTeam, Members: []Member{},
		Waiting: d.Waiting, ControlAt: d.Control}
	if v.Machines == nil {
		v.Machines = []string{}
	}
	for _, p := range d.People {
		v.Members = append(v.Members, Member{ID: p.ID, Name: p.Name, Identity: p.Identity, Role: p.Role, Devices: p.Devices,
			Admin: p.Admin, You: p.ID == sum.Person})
	}
	slices.SortStableFunc(v.Members, func(a, b Member) int { return strings.Compare(a.Name, b.Name) })
	if j := d.Joining; j != nil {
		v.Joining = &TeamJoining{Team: j.Team, Words: j.Words, Control: j.Control.String()}
		if v.Joining.Words == nil {
			v.Joining.Words = []string{}
		}
	}
	return v
}

// AgentFiles is what a project's repository has of the files coding
// agents need (agentsetup).
type AgentFiles struct {
	Project string `json:"project"`
	// Known is false when the project isn't registered or its repository
	// can't be found.
	Known bool `json:"known"`
	MCP   bool `json:"mcp"`
	Hook  bool `json:"hook"`
	Notes bool `json:"notes"` // AGENTS.md
	Done  bool `json:"done"`
	// Other is the project the repository's agents are set up for when
	// that is another one ("shop", or a directory such as "example/"
	// when no registered project is there). A repository has one displacer
	// server per agent, so this one can't be set up without taking them
	// off it.
	Other string `json:"other,omitempty"`
}

// AgentChange is a file set up.
type AgentChange struct {
	Path string `json:"path"`
	What string `json:"what"`
}

// AgentsSetUp is POST /v1/projects/{name}/agents's answer.
type AgentsSetUp struct {
	Project string        `json:"project"`
	Changes []AgentChange `json:"changes"`
}

// agentFiles is AgentFiles from what agentsetup found.
func agentFiles(project string, st agentsetup.Status, ok bool) AgentFiles {
	return AgentFiles{Project: project, Known: ok, MCP: st.MCP, Hook: st.Hook, Notes: st.Notes, Done: ok && st.Done(), Other: st.Other}
}

// teamViewRoutes serves GET /v1/team and a project's coding agent files.
// For a team, /v1/team's summary comes from the detail: the same on a
// daemon, and the fuller one in the demo world.
func teamViewRoutes(mux *http.ServeMux, b Backend) {
	get(mux, "/v1/team", func(r *http.Request) (any, error) {
		sum, err := b.TeamSummary()
		d := b.TeamDetail(r.Context())
		if err != nil && d.Joining == nil {
			return nil, err
		}
		if d.InTeam {
			sum = d.Summary
		}
		v := teamView(sum, d)
		v.Teams = serves(mux, "POST", "/v1/team/join")
		return v, nil
	})
	get(mux, "/v1/projects/{name}/agents", func(r *http.Request) (any, error) {
		p := r.PathValue("name")
		st, ok := b.AgentSetup(p)
		return agentFiles(p, st, ok), nil
	})
	mux.HandleFunc("POST /v1/projects/{name}/agents", func(w http.ResponseWriter, r *http.Request) {
		p := r.PathValue("name")
		ch, err := b.SetUpAgents(p)
		res := AgentsSetUp{Project: p, Changes: []AgentChange{}}
		for _, c := range ch {
			res.Changes = append(res.Changes, AgentChange{Path: c.Path, What: c.What})
		}
		writeJSON(w, res, err)
	})
}

// serves says whether mux has a route for method and path: a build's
// Extension adds the team's routes, and an open build has none.
func serves(mux *http.ServeMux, method, path string) bool {
	r, err := http.NewRequest(method, path, nil)
	if err != nil {
		return false
	}
	_, pattern := mux.Handler(r)
	return pattern != ""
}
