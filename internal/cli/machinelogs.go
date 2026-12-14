package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/wire"
)

// defaultLogTail is how many records `machine logs` shows by default.
const defaultLogTail = 200

func newMachineLogsCmd(e *env) *cobra.Command {
	var in daemon.MachineLogsRequest
	var since string
	cmd := &cobra.Command{
		Use:   "logs NAME",
		Short: "Show a machine's agent log",
		Long: `Show the log of a machine's agent: what the agent itself did, such as
links, moves, updates and refusals. It works over the agent's link, direct
or through a hub, so a server with no SSH and no open ports can still be
debugged. For a service's own output, use displacer logs.

The agent keeps its recent records in memory and in a file under its state
directory that it rotates by size, so this reaches back across restarts but
not forever. It masks tokens, passwords, join codes and credentials in URLs
before a record is kept. Owners and admins only.

  displacer machine logs devbox                    the last 200 lines
  displacer machine logs devbox -f                 and new ones as they come; Ctrl-C to stop
  displacer machine logs devbox --level warn       warnings and errors only
  displacer machine logs devbox --since 1h -n 0    everything from the last hour`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := parseSince(since, time.Now(), &in); err != nil {
				return err
			}
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			shown := 0
			err = cl.MachineLogs(cmd.Context(), args[0], in, func(r wire.LogRecord) error {
				if !r.End {
					shown++
				}
				return printLogRecord(os.Stdout, r, time.Local)
			})
			if err != nil {
				return err
			}
			if shown == 0 && !in.Follow && cmd.Context().Err() == nil {
				fmt.Fprintf(os.Stderr, "Nothing in %s's log matches.\n", args[0])
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVarP(&in.Follow, "follow", "f", false, "keep showing new lines until Ctrl-C")
	f.IntVarP(&in.Tail, "tail", "n", defaultLogTail, "show the last this many lines; 0 for every line it keeps")
	f.StringVar(&since, "since", "", "leave out lines older than this: a duration (30m, 2h, 1d) or a time (2026-12-14 09:30, RFC 3339)")
	f.StringVar(&in.Level, "level", "", "the lowest level to show: debug, info, warn or error")
	return cmd
}

// sinceLayouts are the times --since takes, read in local time unless
// they name a zone.
var sinceLayouts = []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"}

// parseSince sets in.Within from a duration or in.Since from a time. A
// duration is measured on the machine's clock, so a laptop's clock that's
// off doesn't skew it.
func parseSince(s string, now time.Time, in *daemon.MachineLogsRequest) error {
	if s == "" {
		return nil
	}
	if d, err := parseDays(s); err == nil {
		if d <= 0 {
			return fmt.Errorf("--since %s: want a duration above zero", s)
		}
		in.Within = d
		return nil
	}
	for _, l := range sinceLayouts {
		if t, err := time.ParseInLocation(l, s, now.Location()); err == nil {
			in.Since = t
			return nil
		}
	}
	return fmt.Errorf("--since %s: want a duration (30m, 2h, 1d) or a time (2026-12-14 09:30)", s)
}

// parseDays is time.ParseDuration that also takes whole days: "2d".
func parseDays(s string) (time.Duration, error) {
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil {
			return 0, err
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

// printLogRecord writes r as one line: time, level, message, attributes.
// The end-of-backlog marker prints nothing.
func printLogRecord(w io.Writer, r wire.LogRecord, loc *time.Location) error {
	if r.End {
		return nil
	}
	ts := r.Time.In(loc).Format("2006-01-02 15:04:05")
	if r.Dropped > 0 {
		_, err := fmt.Fprintf(w, "%s ----- %d lines left out: this stream fell behind the log\n", ts, r.Dropped)
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %-5s %s", ts, r.Level, r.Msg)
	for _, a := range r.Attrs {
		b.WriteString(" " + a.Key + "=" + quoteLogValue(a.Value))
	}
	b.WriteByte('\n')
	_, err := io.WriteString(w, b.String())
	return err
}

// quoteLogValue quotes v if it's empty or has spaces, quotes or = in it.
func quoteLogValue(v string) string {
	if v == "" || strings.ContainsAny(v, " \t\n\"=") {
		return strconv.Quote(v)
	}
	return v
}
