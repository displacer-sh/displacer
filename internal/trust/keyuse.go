package trust

// keyUse is how a key ID is already used in a team. A key has one job,
// except that a person's device key may also be their admin key.
type keyUse struct {
	root, control, retired, machine bool
	admin                           string // person, if an admin key
	device                          string // person, if a device key (current or revoked)
}

// any reports whether the key has any use in the team.
func (u keyUse) any() bool {
	return u.root || u.control || u.retired || u.machine || u.admin != "" || u.device != ""
}

// keyUse finds every use of the key with this ID, retired ones included.
func (s *State) keyUse(id string) keyUse {
	u := keyUse{root: id == s.root.ID(), control: s.IsControlKey(id), retired: s.retired[id]}
	if a, ok := s.admins[id]; ok {
		u.admin = a.Person
	}
	for _, d := range s.devices {
		if d.Key.ID() == id {
			u.device = d.Person
		}
	}
	for _, m := range s.machines {
		if m.Key.ID() == id {
			u.machine = true
		}
	}
	return u
}

// deviceByKey finds a current device by its key ID.
func (s *State) deviceByKey(id string) (Device, bool) {
	for _, d := range s.devices {
		if !d.Revoked && d.Key.ID() == id {
			return d, true
		}
	}
	return Device{}, false
}

// TLSInUse reports whether the TLS certificate with fingerprint fp was
// ever given to a device or a machine of the team, revoked and removed
// ones included. Such a certificate can't be enrolled again, so a revoked
// laptop's or a removed server's TLS identity never comes back.
func (s *State) TLSInUse(fp string) bool { return s.tlsInUse(fp) }

// tlsInUse is [State.TLSInUse].
func (s *State) tlsInUse(fp string) bool {
	if s.retiredTLS[fp] {
		return true
	}
	for _, d := range s.devices {
		if d.TLS == fp {
			return true
		}
	}
	for _, m := range s.machines {
		if m.TLS == fp {
			return true
		}
	}
	return false
}
