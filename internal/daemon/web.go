package daemon

// WebTeam is read in-process, by the demo world among others. The socket
// API serves the team only as a summary.

// WebTeam is the team this laptop is in, as the sidebar's switcher shows it.
type WebTeam struct {
	Name     string // the team's name; empty before there is one
	Person   string // this person's name in it
	People   int
	Personal bool // working solo: the team's control plane is this daemon's own
}

// WebTeam reads the team from the device; a laptop not in a team yet has
// a zero WebTeam.
func (d *Daemon) WebTeam() WebTeam {
	if d.dev == nil {
		return WebTeam{}
	}
	s, err := d.dev.Summary()
	if err != nil {
		return WebTeam{}
	}
	person := s.Identity
	if s.Person != "" && person == "" {
		person = s.Person
	}
	return WebTeam{Name: s.Name, Person: person, People: s.People, Personal: s.Control.Embedded}
}
