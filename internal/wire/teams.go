package wire

import "time"

// MTeamBase: controller -> agent, TeamBaseParams -> TeamBase. Join (or
// leave) the team's base for one of the owner's projects.
const MTeamBase = "teamBase"

// TeamBaseParams asks the agent for the team's base of an owner's project:
// Repo is the project's GitHub repo, from its git remote, if known; else
// the team base whose compose project has the same name is taken. Leave
// unbinds: the owner runs their own base.
type TeamBaseParams struct {
	Project string `json:"project"`
	Repo    string `json:"repo,omitempty"`
	Leave   bool   `json:"leave,omitempty"`
}

// TeamBase is MTeamBase's answer. Team "" means there is no team base
// for this project here, or this owner can't use it (Note says why), and
// the owner runs their own base.
type TeamBase struct {
	Team     string   `json:"team,omitempty"`
	Repo     string   `json:"repo,omitempty"`
	Project  string   `json:"project,omitempty"` // the team's compose project
	SHA      string   `json:"sha,omitempty"`     // main as running
	Services []string `json:"services,omitempty"`
	// Databases are the base's database servers, as the shared servers
	// they are to members: a role of this owner's own, and the name their
	// worktrees' databases are made under.
	Databases map[string]SharedServer `json:"databases,omitempty"`
	Updated   time.Time               `json:"updated,omitzero"`
	Error     string                  `json:"error,omitempty"` // the last update's, if it failed
	Note      string                  `json:"note,omitempty"`
}
