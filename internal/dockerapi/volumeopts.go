package dockerapi

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/moby/moby/client"

	"displacer.sh/displacer/internal/engine"
)

// VolumeEnsure makes volume name with the compose file's driver,
// driver_opts and labels, and labels of its own (labels on creation; the
// compose file's never replace displacer's). A volume that's already there
// is kept when it was made the same way. One made otherwise is made again
// if it's a tmpfs, which holds nothing worth keeping, and refused if not,
// since making it again would lose its data.
func (c *Client) VolumeEnsure(ctx context.Context, name string, o engine.VolumeOptions, labels map[string]string) error {
	res, err := c.api.VolumeInspect(ctx, name, client.VolumeInspectOptions{})
	err = wrap(err)
	switch {
	case err == nil:
		switch volumeFit(o, res.Volume.Driver, res.Volume.Options) {
		case volumeKeep:
			return nil
		case volumeRefuse:
			return fmt.Errorf("volume %s is already there with %s, but the compose file asks for %s: remove it (docker volume rm %s) to have it made again",
				name, describeVolume(res.Volume.Driver, res.Volume.Options), describeVolume(o.Driver, o.DriverOpts), name)
		}
		if err := c.VolumeRemove(ctx, name); err != nil {
			return fmt.Errorf("volume %s: make it again as a tmpfs: %w", name, err)
		}
	case !errors.Is(err, ErrNotFound):
		return err
	}
	all := maps.Clone(o.Labels)
	if all == nil {
		all = map[string]string{}
	}
	maps.Copy(all, labels)
	_, err = c.api.VolumeCreate(ctx, client.VolumeCreateOptions{
		Name: name, Driver: o.Driver, DriverOpts: o.DriverOpts, Labels: engine.Stamp(all),
	})
	if err != nil {
		return volumeCreateErr(name, o, wrap(err))
	}
	return nil
}

// volumeFitness is what to do with a volume that's already there.
type volumeFitness int

const (
	volumeKeep   volumeFitness = iota // made the way the compose file asks
	volumeRemake                      // a tmpfs made otherwise: nothing to lose
	volumeRefuse                      // made otherwise, and may hold data
)

// volumeFit compares a volume that's there (driver, opts) with how the
// compose file asks for it to be made. Labels don't count: they say
// nothing about where the data is.
func volumeFit(o engine.VolumeOptions, driver string, opts map[string]string) volumeFitness {
	if driverName(o.Driver) == driverName(driver) && maps.Equal(o.DriverOpts, opts) {
		return volumeKeep
	}
	if o.Tmpfs() {
		return volumeRemake
	}
	return volumeRefuse
}

// driverName is a volume driver's name, "local" for the engine's own.
func driverName(d string) string {
	if d == "" {
		return "local"
	}
	return d
}

// describeVolume says how a volume is made: "driver local and no
// driver_opts", "driver local and driver_opts device=tmpfs, type=tmpfs".
func describeVolume(driver string, opts map[string]string) string {
	if len(opts) == 0 {
		return "driver " + driverName(driver) + " and no driver_opts"
	}
	var kv []string
	for _, k := range slices.Sorted(maps.Keys(opts)) {
		kv = append(kv, k+"="+opts[k])
	}
	return "driver " + driverName(driver) + " and driver_opts " + strings.Join(kv, ", ")
}

// volumeCreateErr says why a volume couldn't be made: for a driver other
// than local, most often that the plugin isn't installed on this engine.
func volumeCreateErr(name string, o engine.VolumeOptions, err error) error {
	if d := driverName(o.Driver); d != "local" {
		return fmt.Errorf("volume %s: make it with volume driver %s: %w (is the %s plugin installed on this node's Docker? `docker plugin ls` lists them)", name, d, err, d)
	}
	return fmt.Errorf("volume %s: make it with %s: %w", name, describeVolume(o.Driver, o.DriverOpts), err)
}
