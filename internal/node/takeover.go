package node

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"displacer.sh/displacer/internal/engine"
)

// TakenOver is what TakeOver removed: the projects that had containers
// under the old name, and how many containers and networks went.
type TakenOver struct {
	Projects   []string
	Containers int
	Networks   int
	Left       int // containers from a newer displacer, left alone
}

// TakeOver clears what this machine made while it ran under the node name
// old, after a rename: the containers labelled with it and their projects'
// networks. Docker can't relabel a container, so the controllers start
// each service again under r.Name, on the same named volumes, which carry
// no node name. Anything an owned runtime made (LabelOwner) is another
// person's and is left alone, as is a container from a newer displacer.
// It is for a laptop's runtime, where everything is its user's.
func (r *Runtime) TakeOver(ctx context.Context, old string) (TakenOver, error) {
	var out TakenOver
	if old == "" || old == r.Name {
		return out, nil
	}
	cs, err := r.Engine.List(ctx, LabelNode+"="+old)
	if err != nil {
		return out, err
	}
	var errs []error
	for _, c := range cs {
		p := c.Labels[LabelProject]
		if c.Labels[LabelOwner] != "" || p == "" {
			continue
		}
		if engine.SchemaOf(c.Labels) > engine.SchemaVersion {
			out.Left++
			continue
		}
		if !slices.Contains(out.Projects, p) {
			out.Projects = append(out.Projects, p)
		}
		if err := r.removeGracefully(ctx, c.ID); err != nil {
			errs = append(errs, fmt.Errorf("container %s: %w", c.Name, err))
			continue
		}
		out.Containers++
	}
	nets, err := r.Engine.ListScopes(ctx, LabelNode+"="+old)
	if err != nil {
		return out, errors.Join(append(errs, err)...)
	}
	for name, labels := range nets {
		p := labels[LabelProject]
		if p == "" || name != "dx_"+p+"_"+old {
			continue
		}
		if err := r.Engine.RemoveScope(ctx, name); err != nil && !errors.Is(err, engine.ErrNotFound) {
			errs = append(errs, fmt.Errorf("network %s: %w", name, err))
			continue
		}
		out.Networks++
	}
	slices.Sort(out.Projects)
	r.opts.Log.Info("took over from a former node name", "old", old, "new", r.Name,
		"projects", out.Projects, "containers", out.Containers, "networks", out.Networks)
	return out, errors.Join(errs...)
}
