package device

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"displacer.sh/displacer/internal/trust"
)

// Repos lists the repos the team's machines keep checked out.
func (d *Device) Repos() ([]trust.Repo, error) {
	st, err := d.State()
	if err != nil {
		return nil, err
	}
	return st.Repos(), nil
}

// SetRepo signs which branch of a GitHub repo the machines with any of
// tags keep checked out, or every machine when tags is empty. Admins only.
//
// A build before [trust.ReposSince] stops reading the team's log at a repo
// record, so it refuses until the team's minimum build is at least that:
// every device and machine then reads it.
func (d *Device) SetRepo(ctx context.Context, repo, branch string, tags []string) error {
	if tags == nil {
		tags = []string{}
	}
	body := trust.RepoSetBody{Repo: repo, Branch: branch, MachineTags: slices.Sorted(slices.Values(tags))}
	if err := body.Validate(); err != nil {
		return err
	}
	if err := d.reposReadable(); err != nil {
		return err
	}
	_, err := d.adminRecord(ctx, trust.KindRepoSet, body)
	return err
}

// RemoveRepo stops the team's machines fetching repo. Admins only.
func (d *Device) RemoveRepo(ctx context.Context, repo string) error {
	body := trust.RepoRemoveBody{Repo: repo}
	if err := body.Validate(); err != nil {
		return err
	}
	_, err := d.adminRecord(ctx, trust.KindRepoRemove, body)
	return err
}

// reposReadable refuses while the team's minimum build is below
// [trust.ReposSince], when a device or machine might still run a build that
// can't read repo records.
func (d *Device) reposReadable() error {
	st, err := d.State()
	if err != nil {
		return err
	}
	if !trust.BuildAtLeast(st.MinBuild(), trust.ReposSince) && !trust.BuildAtLeast(d.o.Build, trust.ReposSince) {
		return fmt.Errorf("repo records need displacer %s or newer on every laptop and server, and this device runs %s: "+
			"update it, and the rest of the team, then run `displacer team min-build %s`",
			trust.ReposSince, cmp.Or(d.o.Build, "an unnamed build"), trust.ReposSince)
	}
	if !trust.BuildAtLeast(st.MinBuild(), trust.ReposSince) {
		return fmt.Errorf("older displacer builds can't read repo records and would stop reading the team's log: "+
			"once every laptop and server runs %s or newer, run `displacer team min-build %s` and try again",
			trust.ReposSince, trust.ReposSince)
	}
	return nil
}
