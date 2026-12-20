package trust

import "fmt"

// KindTeamName renames the team. The team record gave it its first name,
// which [State.FoundingName] keeps: names a machine makes from the team's
// (its shared servers' and team bases' keys) don't change with a rename.
const KindTeamName = "team.name"

// TeamNameSince is the first release that reads team.name records. A build
// before it stops reading the team's log at the first one, so a device or
// the web app signs one only once the team's minimum build is at least
// this, when every device and machine the team accepts reads it.
const TeamNameSince = "0.4.0"

// TeamNameBody is the team's new name. It's checked as the team record's
// name is.
type TeamNameBody struct {
	Name string `json:"name"`
}

// Validate checks the body's fields on their own.
func (b TeamNameBody) Validate() error { return checkName("team name", b.Name) }

// applyTeamName renames the team, signed by an admin or the root key. A
// rename to the name it has is refused, so every team.name changes
// something.
func applyTeamName(s *State, r Record, g signer) (func(), error) {
	b, err := decode[TeamNameBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an owner or admin")
	}
	if b.Name == s.name {
		return nil, fmt.Errorf("%w: record %d: the team is already named %q", ErrInvalid, r.Seq, b.Name)
	}
	return func() { s.name = b.Name }, nil
}

// FoundingName is the name the team record gave the team. A rename
// changes [State.TeamName] and never this.
func (s *State) FoundingName() string { return s.founding }

// NamesReadable reports whether every build the team accepts reads
// team.name records: whether its minimum build is at least
// [TeamNameSince].
func (s *State) NamesReadable() bool { return BuildAtLeast(s.minBuild, TeamNameSince) }
