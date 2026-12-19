package trust

import "slices"

// applyDeviceAdd enrolls a device, signed by an admin or by another current
// device of the same person. Its key may be the same person's admin key but
// nothing else, and its TLS certificate must never have been used.
func applyDeviceAdd(s *State, r Record, g signer) (func(), error) {
	b, err := decode[DeviceAddBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() && !g.isDeviceOf(b.Person) {
		return nil, notAllowed(r, "an admin or another device of the same person")
	}
	if _, ok := s.Person(b.Person); !ok {
		return nil, invalid(r, "no person %s", b.Person)
	}
	if _, ok := s.devices[b.ID]; ok {
		return nil, invalid(r, "device %s already exists", b.ID)
	}
	id := b.Key.ID()
	u := s.keyUse(id)
	switch {
	case u.root || u.control || u.retired || u.machine || u.device != "":
		return nil, invalid(r, "key %s is already in use", id)
	case u.admin != "" && u.admin != b.Person:
		return nil, invalid(r, "key %s is another person's admin key", id)
	}
	if s.tlsInUse(b.TLS) {
		return nil, invalid(r, "TLS fingerprint %s is already in use", b.TLS)
	}
	d := Device{ID: b.ID, Person: b.Person, Key: b.Key.clone(), TLS: b.TLS, Name: b.Name}
	return func() { s.devices[b.ID] = d }, nil
}

// applyDeviceRevoke revokes a device, signed by an admin or by a current
// device of the same person, the device itself included.
func applyDeviceRevoke(s *State, r Record, g signer) (func(), error) {
	b, err := decode[DeviceRevokeBody](r)
	if err != nil {
		return nil, err
	}
	d, ok := s.devices[b.ID]
	ownDevice := ok && g.isDeviceOf(d.Person)
	if !g.mayAdmin() && !ownDevice {
		return nil, notAllowed(r, "an admin or a device of the same person")
	}
	if !ok || d.Revoked {
		return nil, invalid(r, "no current device %s", b.ID)
	}
	return func() { s.revokeDevice(b.ID) }, nil
}

// revokeDevice marks a device revoked, retires its key, and drops the
// admin key it may also have been: a lost laptop loses both.
func (s *State) revokeDevice(id string) {
	d := s.devices[id]
	d.Revoked = true
	s.devices[id] = d
	kid := d.Key.ID()
	s.retired[kid] = true
	delete(s.admins, kid)
}

// applyMachineAdd enrolls a machine, signed by an admin. Its key and TLS
// certificate must have no other use in the team.
func applyMachineAdd(s *State, r Record, g signer) (func(), error) {
	b, err := decode[MachineAddBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	if _, ok := s.machines[b.Name]; ok {
		return nil, invalid(r, "machine %s already exists", b.Name)
	}
	if id := b.Key.ID(); s.keyUse(id).any() {
		return nil, invalid(r, "key %s is already in use", id)
	}
	if s.tlsInUse(b.TLS) {
		return nil, invalid(r, "TLS fingerprint %s is already in use", b.TLS)
	}
	m := Machine{Name: b.Name, Key: b.Key.clone(), TLS: b.TLS, Tags: slices.Clone(b.Tags)}
	var opt MachineAddOptional
	if DecodeOptional(r, &opt) == nil {
		m.Addr = opt.Addr
	}
	return func() { s.machines[b.Name] = m }, nil
}

// applyMachineTags replaces a machine's tags.
func applyMachineTags(s *State, r Record, g signer) (func(), error) {
	b, err := decode[MachineTagsBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	m, ok := s.machines[b.Name]
	if !ok {
		return nil, invalid(r, "no machine %s", b.Name)
	}
	return func() {
		m.Tags = slices.Clone(b.Tags)
		s.machines[b.Name] = m
	}, nil
}

// applyMachineRemove removes a machine and retires its key and its TLS
// certificate, so neither can be enrolled again: a machine that comes
// back joins with a new identity.
func applyMachineRemove(s *State, r Record, g signer) (func(), error) {
	b, err := decode[MachineRemoveBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	m, ok := s.machines[b.Name]
	if !ok {
		return nil, invalid(r, "no machine %s", b.Name)
	}
	return func() {
		delete(s.machines, b.Name)
		s.retired[m.Key.ID()] = true
		s.retiredTLS[m.TLS] = true
	}, nil
}

// applyPolicy replaces the policy document, which trust keeps unparsed.
func applyPolicy(s *State, r Record, g signer) (func(), error) {
	b, err := decode[PolicyBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	return func() { s.policy = []byte(b.Document) }, nil
}

// applyEnvSet creates or updates an environment. Its version must be
// above any the name has had, even before an env.remove, so an old
// envelope can't be replayed. Every recipient must be a current device,
// machine or admin key.
func applyEnvSet(s *State, r Record, g signer) (func(), error) {
	b, err := decode[EnvSetBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	if old := s.envMax[b.Name]; b.Version <= old {
		return nil, invalid(r, "version %d is not after %d", b.Version, old)
	}
	for _, id := range b.Recipients {
		if _, ok := s.RecipientKey(id); !ok {
			return nil, invalid(r, "recipient %s is not a current device, machine or admin key", id)
		}
	}
	e := Env{
		Name:        b.Name,
		MachineTags: slices.Clone(b.MachineTags),
		Laptops:     b.Laptops,
		Recipients:  slices.Clone(b.Recipients),
		Version:     b.Version,
		SHA256:      b.SHA256,
	}
	return func() {
		s.envs[b.Name] = e
		s.envMax[b.Name] = e.Version
	}, nil
}

// applyEnvRemove removes an environment. The name keeps its highest
// version, so a later env.set must go above it.
func applyEnvRemove(s *State, r Record, g signer) (func(), error) {
	b, err := decode[EnvRemoveBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	if _, ok := s.envs[b.Name]; !ok {
		return nil, invalid(r, "no environment %s", b.Name)
	}
	return func() { delete(s.envs, b.Name) }, nil
}
