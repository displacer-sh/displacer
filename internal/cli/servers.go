package cli

import (
	"context"
	"fmt"
	"sort"

	"github.com/spf13/cobra"
)

// machineNames lists the team's machines, sorted, asking the daemon
// (started if it isn't running). They're the servers a project's services
// may be placed on.
func (e *env) machineNames(ctx context.Context) ([]string, error) {
	cl, err := e.ensured()
	if err != nil {
		return nil, err
	}
	ms, err := cl.Machines(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(ms))
	for _, m := range ms {
		names = append(names, m.Name)
	}
	sort.Strings(names)
	return names, nil
}

// findMachine resolves ref, a machine's name or address, to its name.
func (e *env) findMachine(ctx context.Context, ref string) (string, error) {
	cl, err := e.ensured()
	if err != nil {
		return "", err
	}
	ms, err := cl.Machines(ctx)
	if err != nil {
		return "", err
	}
	for _, m := range ms {
		if m.Name == ref || m.Addr != "" && m.Addr == ref {
			return m.Name, nil
		}
	}
	return "", fmt.Errorf("no team machine named or at %q; `displacer machine ls` lists them", ref)
}

// placedOn lists the running instances' services placed on node, as
// "instance/service". Without a daemon nothing is running, so nothing is.
func placedOn(cmd *cobra.Command, e *env, node string) []string {
	cl, err := e.runningClient()
	if err != nil {
		return nil
	}
	in, err := cl.Info(cmd.Context())
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range in.Projects {
		st, err := cl.Status(cmd.Context(), p.Name)
		if err != nil {
			continue
		}
		for _, s := range st.Services {
			if s.Placement == node && (st.Base == "" || s.Forked) {
				out = append(out, p.Name+"/"+s.Service)
			}
		}
	}
	return out
}
