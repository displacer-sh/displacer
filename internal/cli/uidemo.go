package cli

import (
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/demo"
)

// newUIDemoCmd is the hidden `displacer ui-demo`. It serves the app's
// built UI over a demo world (the demo package) rather than a daemon: a
// made-up team, machines and projects, read only. It's for building the UI
// in a browser and for its Playwright tests, and touches no daemon,
// container or setting.
func newUIDemoCmd(_ *env) *cobra.Command {
	var listen, scenario, app string
	cmd := &cobra.Command{
		Use:    "ui-demo",
		Short:  "Serve the app's UI over a demo world, for building the UI",
		Args:   cobra.NoArgs,
		Hidden: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d, err := demo.Open(scenario)
			if err != nil {
				return err
			}
			host, _, err := net.SplitHostPort(listen)
			if err != nil {
				return err
			}
			if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
				return errors.New("ui-demo listens on loopback only")
			}
			ln, err := net.Listen("tcp", listen)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), "http://"+ln.Addr().String()+"/"); err != nil {
				_ = ln.Close()
				return err
			}
			ctx, stop := signalContext()
			defer stop()
			return serveAppDemo(ctx, ln, d, app)
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "127.0.0.1:7499", "loopback address to serve on")
	cmd.Flags().StringVar(&app, "app", "ui/dist", "the app's built UI (make ui)")
	cmd.Flags().StringVar(&scenario, "scenario", demo.Default, "the world's state: "+strings.Join(demo.Scenarios, ", "))
	return cmd
}
