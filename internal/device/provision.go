package device

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"time"

	"displacer.sh/displacer/internal/pairing"
	"displacer.sh/displacer/internal/provision"
	"displacer.sh/displacer/internal/statefile"
	"displacer.sh/displacer/internal/trust"
)

// pendingFile (pending.json) holds the join credentials `displacer machine
// new` made that no machine has used yet. Each is a secret until it's
// used, so the file is 0600 like the rest of the directory.
const pendingFile = "pending.json"

// Limits on how long a join credential may be made to last.
const (
	// MinPendingTTL is the shortest a join credential may last.
	MinPendingTTL = time.Minute
	// MaxPendingTTL is the longest a join credential may last.
	MaxPendingTTL = 7 * 24 * time.Hour
)

// PendingMachine is a machine `displacer machine new` made a join
// credential for, which hasn't joined yet.
type PendingMachine struct {
	// Name is the name the machine joins under.
	Name string `json:"name"`
	// Tags are the tags it gets when it joins.
	Tags []string `json:"tags"`
	// Created is when the credential was made, to the second.
	Created time.Time `json:"created"`
	// Expires is when the credential stops working.
	Expires time.Time `json:"expires"`
}

// pendingEntry is a PendingMachine with its credential, as pending.json
// keeps it.
type pendingEntry struct {
	PendingMachine
	Credential string `json:"credential"`
}

// pendingDoc is pending.json.
type pendingDoc struct {
	Machines []pendingEntry `json:"machines"`
}

// NewPending makes a one-time join credential for a machine named name,
// good for ttl, which joins with tags. Admins only. It refuses a name the
// team has, or one that already has a credential waiting, which has to be
// cancelled first. The credential is bound to the team's root key, so it
// stops counting if this device leaves the team.
func (d *Device) NewPending(name string, ttl time.Duration, tags []string) (provision.Credential, error) {
	if _, err := d.adminKey(); err != nil {
		return provision.Credential{}, err
	}
	switch {
	case !trust.ValidMachineName(name):
		return provision.Credential{}, fmt.Errorf("machine name %q is not valid", name)
	case ttl < MinPendingTTL || ttl > MaxPendingTTL:
		return provision.Credential{}, fmt.Errorf("a join credential lasts from %s to %s, not %s", MinPendingTTL, MaxPendingTTL, ttl)
	}
	for _, t := range tags {
		if !trust.ValidTag(t) {
			return provision.Credential{}, fmt.Errorf("tag %q is not valid", t)
		}
	}
	st, err := d.State()
	if err != nil {
		return provision.Credential{}, err
	}
	if _, ok := st.Machine(name); ok {
		return provision.Credential{}, fmt.Errorf("machine %s is already in the team", name)
	}
	d.pendMu.Lock()
	defer d.pendMu.Unlock()
	es, err := d.pendingLocked()
	if err != nil {
		return provision.Credential{}, err
	}
	if slices.ContainsFunc(es, func(e pendingEntry) bool { return e.Name == name }) {
		return provision.Credential{}, fmt.Errorf("%s already has a join credential waiting: `displacer machine cancel %s` first", name, name)
	}
	now := d.o.Now()
	cred, err := provision.New(st.Root().ID(), now.Add(ttl))
	if err != nil {
		return provision.Credential{}, err
	}
	if tags == nil {
		tags = []string{}
	}
	es = append(es, pendingEntry{PendingMachine: PendingMachine{Name: name, Tags: slices.Sorted(slices.Values(tags)),
		Created: now.UTC().Truncate(time.Second), Expires: cred.Expires}, Credential: cred.String()})
	return cred, d.savePendingLocked(es)
}

// PendingMachines lists the machines waiting to join with a credential,
// by name. Expired credentials are dropped.
func (d *Device) PendingMachines() ([]PendingMachine, error) {
	d.pendMu.Lock()
	defer d.pendMu.Unlock()
	es, err := d.pendingLocked()
	if err != nil {
		return nil, err
	}
	out := make([]PendingMachine, 0, len(es))
	for _, e := range es {
		out = append(out, e.PendingMachine)
	}
	return out, nil
}

// CancelPending forgets a machine's join credential, so it works for
// nobody.
func (d *Device) CancelPending(name string) error {
	d.pendMu.Lock()
	defer d.pendMu.Unlock()
	es, err := d.pendingLocked()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(es, func(e pendingEntry) bool { return e.Name == name })
	if i < 0 {
		return fmt.Errorf("%s has no join credential waiting", name)
	}
	return d.savePendingLocked(slices.Delete(es, i, i+1))
}

// AddPending adds a machine that waits on the hub with the credential made
// for it: it reaches hub:NAME proving the credential's code, and the
// machine must prove it back (the tunnel's token proof), so only a server
// holding the code gets in. That stands in for comparing six words. Then
// it signs machine.add, sends the log, and forgets the credential.
func (d *Device) AddPending(ctx context.Context, name string) (MachineInfo, error) {
	return d.addPending(ctx, name, pairing.ViaHub+name)
}

// addPending is AddPending with the machine at addr. Once machine.add is
// signed the credential is spent, so it's forgotten even when sending the
// log fails.
func (d *Device) addPending(ctx context.Context, name, addr string) (MachineInfo, error) {
	e, err := d.takeForAdd(name)
	if err != nil {
		return MachineInfo{}, err
	}
	cred, err := provision.Parse(e.Credential)
	if err != nil {
		return MachineInfo{}, err
	}
	if _, err := d.OfferMachine(ctx, name, addr, cred.Code); err != nil {
		return MachineInfo{}, err
	}
	mi, err := d.ConfirmMachine(ctx, name, e.Tags)
	if st, serr := d.State(); serr == nil {
		if _, in := st.Machine(name); in {
			_ = d.CancelPending(name)
		}
	}
	return mi, err
}

// takeForAdd returns name's entry if it can still be used. One for a
// machine the team has by now is dropped.
func (d *Device) takeForAdd(name string) (pendingEntry, error) {
	st, err := d.State()
	if err != nil {
		return pendingEntry{}, err
	}
	d.pendMu.Lock()
	defer d.pendMu.Unlock()
	es, err := d.pendingLocked()
	if err != nil {
		return pendingEntry{}, err
	}
	i := slices.IndexFunc(es, func(e pendingEntry) bool { return e.Name == name })
	if i < 0 {
		return pendingEntry{}, fmt.Errorf("%s has no join credential waiting", name)
	}
	if _, in := st.Machine(name); in {
		return pendingEntry{}, errors.Join(fmt.Errorf("%s is already in the team", name), d.savePendingLocked(slices.Delete(es, i, i+1)))
	}
	return es[i], nil
}

// pendingLocked reads pending.json, dropping entries that expired or are
// for another team's root key (the device left or made another team).
// d.pendMu is held.
func (d *Device) pendingLocked() ([]pendingEntry, error) {
	var doc pendingDoc
	if _, err := statefile.V1.Load(d.path(pendingFile), &doc); err != nil {
		return nil, err
	}
	es := doc.Machines
	root := ""
	if st, err := d.State(); err == nil {
		root = st.Root().ID()
	}
	now := d.o.Now()
	keep := es[:0]
	for _, e := range es {
		c, err := provision.Parse(e.Credential)
		if err != nil || c.Expired(now) || c.Root != root {
			continue
		}
		keep = append(keep, e)
	}
	if len(keep) != len(es) {
		if err := d.savePendingLocked(keep); err != nil {
			return nil, err
		}
	}
	sort.Slice(keep, func(i, j int) bool { return keep[i].Name < keep[j].Name })
	return keep, nil
}

// savePendingLocked writes es to pending.json, removing the file when es
// is empty. d.pendMu is held.
func (d *Device) savePendingLocked(es []pendingEntry) error {
	if len(es) == 0 {
		if err := os.Remove(d.path(pendingFile)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return writeJSON(d.path(pendingFile), pendingDoc{Machines: es})
}
