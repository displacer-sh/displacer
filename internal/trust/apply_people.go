package trust

// applyAdminAdd makes a key an admin key, signed by the root key only. The
// key may already be the same person's device key, and nothing else.
func applyAdminAdd(s *State, r Record, g signer) (func(), error) {
	b, err := decode[AdminBody](r)
	if err != nil {
		return nil, err
	}
	if !g.root {
		return nil, notAllowed(r, "the root key")
	}
	if p, ok := s.people[b.Person]; ok && p.Removed {
		return nil, invalid(r, "person %s was removed", b.Person)
	}
	id := b.Key.ID()
	u := s.keyUse(id)
	switch {
	case u.admin != "":
		return nil, invalid(r, "key %s is already an admin key", id)
	case u.control || u.machine || u.retired:
		return nil, invalid(r, "key %s is in use for something else", id)
	case u.device != "" && u.device != b.Person:
		return nil, invalid(r, "key %s is another person's device key", id)
	}
	return func() { s.admins[id] = Admin{Person: b.Person, Key: b.Key.clone()} }, nil
}

// applyAdminRemove stops a key being an admin key, signed by the root key
// only. The record must name the key's person too.
func applyAdminRemove(s *State, r Record, g signer) (func(), error) {
	b, err := decode[AdminBody](r)
	if err != nil {
		return nil, err
	}
	if !g.root {
		return nil, notAllowed(r, "the root key")
	}
	id := b.Key.ID()
	a, ok := s.admins[id]
	if !ok || a.Person != b.Person {
		return nil, invalid(r, "key %s is not an admin key of person %s", id, b.Person)
	}
	return func() { delete(s.admins, id) }, nil
}

// applyControlKey lets a key sign certificates. A control key must be no
// one else's key, since a control plane isn't trusted to sign records or
// read secrets.
func applyControlKey(s *State, r Record, g signer) (func(), error) {
	b, err := decode[ControlKeyBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	id := b.Key.ID()
	if s.keyUse(id).any() {
		return nil, invalid(r, "key %s is already in use", id)
	}
	return func() { s.control[id] = b.Key.clone() }, nil
}

// applyControlRemove stops a control key signing certificates and retires
// it, so it can't come back as any other key.
func applyControlRemove(s *State, r Record, g signer) (func(), error) {
	b, err := decode[ControlRemoveBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	if !s.IsControlKey(b.Key) {
		return nil, invalid(r, "key %s is not a control key", b.Key)
	}
	return func() {
		delete(s.control, b.Key)
		s.retired[b.Key] = true
	}, nil
}

// applyPersonAdd adds a person. Only the root key may add an owner. An ID
// is never reused, but a removed person's identity may join again as a new
// person.
func applyPersonAdd(s *State, r Record, g signer) (func(), error) {
	b, err := decode[PersonAddBody](r)
	if err != nil {
		return nil, err
	}
	if b.Role == RoleOwner && !g.root {
		return nil, notAllowed(r, "the root key to add an owner")
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	if _, ok := s.people[b.ID]; ok {
		return nil, invalid(r, "person %s already exists", b.ID)
	}
	if _, ok := s.PersonByIdentity(b.Identity); ok {
		return nil, invalid(r, "identity %s already belongs to a person", b.Identity)
	}
	p := Person{ID: b.ID, Name: b.Name, Identity: b.Identity, Role: b.Role}
	return func() { s.people[b.ID] = p }, nil
}

// applyPersonRole changes a person's role. Only the root key may make
// someone an owner or change an owner's role.
func applyPersonRole(s *State, r Record, g signer) (func(), error) {
	b, err := decode[PersonRoleBody](r)
	if err != nil {
		return nil, err
	}
	p, ok := s.Person(b.ID)
	if ok && (p.Role == RoleOwner || b.Role == RoleOwner) && !g.root {
		return nil, notAllowed(r, "the root key to change an owner")
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	if !ok {
		return nil, invalid(r, "no person %s", b.ID)
	}
	return func() {
		p.Role = b.Role
		s.people[b.ID] = p
	}, nil
}

// applyPersonRemove removes a person, revokes their devices and drops their
// admin keys. Only the root key may remove an owner.
func applyPersonRemove(s *State, r Record, g signer) (func(), error) {
	b, err := decode[PersonRemoveBody](r)
	if err != nil {
		return nil, err
	}
	p, ok := s.Person(b.ID)
	if ok && p.Role == RoleOwner && !g.root {
		return nil, notAllowed(r, "the root key to remove an owner")
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	if !ok {
		return nil, invalid(r, "no person %s", b.ID)
	}
	return func() {
		p.Removed = true
		s.people[b.ID] = p
		for id, d := range s.devices {
			if d.Person == b.ID && !d.Revoked {
				s.revokeDevice(id)
			}
		}
		for id, a := range s.admins {
			if a.Person == b.ID {
				delete(s.admins, id)
			}
		}
	}, nil
}
