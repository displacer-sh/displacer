package cli

import (
	"context"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
)

func newPortCmd(e *env) *cobra.Command {
	return projectCmd(e, &cobra.Command{
		Use:   "port SERVICE [PORT]",
		Short: "Print a service's localhost address",
		Long: `Print the address this machine uses to reach a service's port. In a
worktree, a forked service has its own port and an unforked one uses the
base's. Without PORT, print every published port.

  displacer port db 5432
  curl http://$(displacer port api)/health`,
		Args: cobra.RangeArgs(1, 2),
	}, func(ctx context.Context, cl *daemon.Client, project string, args []string) error {
		st, err := cl.Status(ctx, project)
		if err != nil {
			return err
		}
		want := 0
		if len(args) == 2 {
			if want, err = strconv.Atoi(args[1]); err != nil {
				return fmt.Errorf("port %q: want a container port number", args[1])
			}
		}
		lines, err := portLines(st, args[0], want)
		if err != nil {
			return err
		}
		for _, l := range lines {
			fmt.Println(l)
		}
		return nil
	})
}

// portLines answers `displacer port`: want 0 means every port.
func portLines(st controller.Status, svc string, want int) ([]string, error) {
	for _, s := range st.Services {
		if s.Service != svc {
			continue
		}
		var lines []string
		for _, hp := range s.HostPorts {
			switch {
			case want != 0 && hp.Container == want:
				return []string{hp.Addr()}, nil
			case want == 0:
				lines = append(lines, fmt.Sprintf("%d -> %s", hp.Container, hp.Addr()))
			}
		}
		switch {
		case want != 0:
			return nil, fmt.Errorf("%s has no published port %d in %s", svc, want, st.ID)
		case len(lines) == 0:
			return nil, fmt.Errorf("%s publishes no ports in %s", svc, st.ID)
		case len(lines) == 1:
			return []string{s.HostPorts[0].Addr()}, nil
		}
		return lines, nil
	}
	return nil, fmt.Errorf("unknown service %q", svc)
}
