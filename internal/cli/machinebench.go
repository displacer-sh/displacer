package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/docker/go-units"
	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/daemon"
)

// smallUDPBuffer is a hole-punching socket's receive buffer below which
// the bench says to raise it: half the 7 MiB displacer asks for.
const smallUDPBuffer = 7 << 20 / 2

func newMachineBenchCmd(e *env) *cobra.Command {
	var size string
	cmd := &cobra.Command{
		Use:   "bench NAME",
		Short: "Measure the link to a machine",
		Long: `Measure the link to a machine the way displacer uses it: a few round trips,
then data up to the machine and back down, over the same link that moves
volumes and carries connections. Compare it with your network's own speed
to tell a slow link from a slow network.

It sends 32 MB each way unless --size says otherwise, so it uses that
much of a metered connection. A machine running an older displacer can't
be measured until it's updated (displacer machine update NAME).

  displacer machine bench do
  displacer machine bench do --size 100MB`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := units.FromHumanSize(size)
			if err != nil || n <= 0 {
				return fmt.Errorf("--size %q: want a size such as 10MB or 1GB", size)
			}
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "Measuring the link to %s with %s each way…\n", args[0], units.HumanSize(float64(n)))
			res, err := cl.MachineBench(cmd.Context(), args[0], daemon.MachineBenchRequest{Bytes: n})
			if err != nil {
				return err
			}
			return printBench(os.Stdout, res)
		},
	}
	cmd.Flags().StringVar(&size, "size", "32MB", "how much to send each way: 10MB, 1GB and the like")
	return cmd
}

// printBench shows what a bench measured.
func printBench(w io.Writer, b daemon.MachineBench) error {
	path := b.Path
	if b.Via != "" {
		path += " via " + b.Via
	}
	var s strings.Builder
	fmt.Fprintf(&s, "link     %s\n", path)
	fmt.Fprintf(&s, "rtt      %s\n", b.RTT.Round(100*time.Microsecond))
	fmt.Fprintf(&s, "up       %s\n", rate(b.Bytes, b.Up))
	fmt.Fprintf(&s, "down     %s\n", rate(b.Bytes, b.Down))
	if b.Path == "p2p" {
		fmt.Fprintf(&s, "udp      %s here, %s on %s\n", bufSize(b.LocalUDPBuffer), bufSize(b.UDPBuffer), b.Machine)
		if b.UDPBuffer > 0 && b.UDPBuffer < smallUDPBuffer {
			fmt.Fprintf(&s, "\n%s's UDP receive buffer is small, which slows data sent to it. On Linux, raise it:\n"+
				"  sysctl -w net.core.rmem_max=7340032 net.core.wmem_max=7340032\n", b.Machine)
		}
	}
	_, err := io.WriteString(w, s.String())
	return err
}

// rate is n bytes over d as megabytes and megabits a second.
func rate(n int64, d time.Duration) string {
	if d <= 0 {
		return "-"
	}
	mbs := float64(n) / d.Seconds() / 1e6
	return fmt.Sprintf("%.1f MB/s (%.0f Mbit/s, %s in %s)", mbs, mbs*8, units.HumanSize(float64(n)), d.Round(10*time.Millisecond))
}

// bufSize is a UDP buffer's size, or "unknown".
func bufSize(n int) string {
	if n <= 0 {
		return "unknown"
	}
	return units.BytesSize(float64(n))
}
