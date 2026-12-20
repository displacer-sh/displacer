package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/device"
)

// newTeamCmd is `displacer team`: the team this machine is in. Solo use is a
// team of one, made when the daemon first starts.
func newTeamCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "team",
		Short: "Show or set up your team",
		Long: `Your team: its people, devices, machines, environments and policy, kept
as a log of signed records. On your own you are a team of one, made when
the daemon first starts, with its control plane inside the daemon.

With no subcommand, team shows your team.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return showTeam(cmd.Context(), e) },
	}
	show := &cobra.Command{
		Use:   "show",
		Short: "Show your team",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return showTeam(cmd.Context(), e) },
	}
	cmd.AddCommand(show, newTeamCreateCmd(e), newTeamLeaveCmd(e), newTeamOwnCmd(e), newTeamShareCmd(e))
	cmd.AddCommand(newTeamMinBuildCmd(e), newTeamRenameCmd(e), newTeamRepoCmd(e))
	return cmd
}

// ensured is a client of a running daemon, started if it isn't.
func (e *env) ensured() (*daemon.Client, error) {
	cl := e.client()
	if err := cl.Ensure(e.cfg, e.envFile); err != nil {
		return nil, err
	}
	return cl, nil
}

// showTeam prints the team this machine is in, as a two-column table.
func showTeam(ctx context.Context, e *env) error {
	cl, err := e.ensured()
	if err != nil {
		return err
	}
	s, err := cl.Team(ctx)
	if err != nil {
		return err
	}
	role := s.Role
	if s.Root {
		role += ", holding the root key"
	}
	t := newTable()
	t.row("team", fmt.Sprintf("%s (%s)", s.Name, s.Team))
	t.row("you", fmt.Sprintf("%s, %s", s.Identity, role))
	t.row("people", s.People)
	t.row("machines", orDash(strings.Join(s.Machines, ", ")))
	t.row("control plane", s.Control.String())
	t.row("log head", s.Head)
	t.row("min build", orDash(s.MinBuild))
	t.row("this build", orDash(s.Build))
	if s.Blocked != "" {
		t.row("log stopped", s.Blocked)
	}
	return t.flush()
}

func newTeamCreateCmd(e *env) *cobra.Command {
	var in daemon.TeamCreateRequest
	cmd := &cobra.Command{
		Use:   "create NAME --identity EMAIL",
		Short: "Create a team, with you as its owner",
		Long: `Create a team with you as its owner. This device keeps the team's root key.

The team's control plane runs inside your daemon: a team of one, which is
what the daemon makes by itself on first start.

  displacer team create personal --identity alice@example.com`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.Name = args[0]
			in.ControlAddr, in.ControlFP = flagValue(cmd, "control"), flagValue(cmd, "control-fp")
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			s, err := cl.TeamCreate(cmd.Context(), in)
			if err != nil {
				return err
			}
			fmt.Printf("created team %s (%s), owned by %s; control plane: %s\n", s.Name, s.Team, s.Identity, s.Control.String())
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&in.Identity, "identity", "", "your email, or github:LOGIN")
	f.StringVar(&in.PersonName, "name", "", "your name (default: the identity)")
	_ = cmd.MarkFlagRequired("identity")
	return cmd
}

// newTeamLeaveCmd is `displacer team leave`. Off a team, it cancels a
// request to join one that waits for approval, or with --new-certificate
// only replaces the certificate.
func newTeamLeaveCmd(e *env) *cobra.Command {
	var yes, newCert bool
	cmd := &cobra.Command{
		Use:   "leave",
		Short: "Leave your team and delete its keys and log from this machine",
		Long: `Leave your team: this deletes the team's keys, log and machines list from
this machine, and for a team of one its control plane and everything in it.
It can't be undone. The daemon then makes no team by itself; create or join
one.

--new-certificate also replaces this laptop's certificate (the daemon
stops and makes a new one when it next starts). A laptop whose device was
revoked needs it to join that team again.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			s, err := cl.Team(cmd.Context())
			if err != nil && !newCert {
				if req, jerr := cl.PendingJoin(cmd.Context()); jerr == nil {
					return cancelJoin(cmd, cl, req, yes)
				}
			}
			if err != nil && newCert {
				return leaveNewCert(cmd, cl, yes)
			}
			if err != nil {
				return err
			}
			what := "the team's keys and log on this machine"
			if s.Control.Embedded {
				what = "the whole team, since its control plane runs here"
			}
			if !yes && !confirm(fmt.Sprintf("Leave team %s? This deletes %s and can't be undone.", s.Name, what)) {
				return errSilent
			}
			if err := cl.TeamLeave(cmd.Context(), newCert); err != nil {
				return err
			}
			fmt.Printf("left team %s\n", s.Name)
			if newCert {
				fmt.Println("the daemon stopped; it makes a new certificate when it next starts")
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask")
	cmd.Flags().BoolVar(&newCert, "new-certificate", false, "also replace this laptop's certificate")
	return cmd
}

// cancelJoin cancels a join waiting for approval.
func cancelJoin(cmd *cobra.Command, cl *daemon.Client, req device.JoinRequest, yes bool) error {
	if !yes && !confirm(fmt.Sprintf("Cancel your request to join team %s?", req.Team)) {
		return errSilent
	}
	if err := cl.TeamLeave(cmd.Context(), false); err != nil {
		return err
	}
	fmt.Printf("cancelled the request to join team %s\n", req.Team)
	return nil
}

// leaveNewCert replaces the certificate of a laptop that isn't in a team.
func leaveNewCert(cmd *cobra.Command, cl *daemon.Client, yes bool) error {
	if !yes && !confirm("Replace this laptop's certificate? Pairings made with it stop working.") {
		return errSilent
	}
	if err := cl.TeamLeave(cmd.Context(), true); err != nil {
		return err
	}
	fmt.Println("the daemon stopped; it makes a new certificate when it next starts")
	return nil
}

// confirm asks a yes or no question on the terminal. Only y or yes is yes.
func confirm(question string) bool {
	fmt.Printf("%s [y/N] ", question)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		fmt.Println()
		return false
	}
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}

// flagValue is the value of cmd's flag name, or "" if cmd has no such
// flag. A build's extension may add flags to an open core command, which
// reads them this way.
func flagValue(cmd *cobra.Command, name string) string {
	if f := cmd.Flags().Lookup(name); f != nil {
		return f.Value.String()
	}
	return ""
}

// words is the six words both screens show, on one line.
func words(w []string) string { return strings.Join(w, " ") }
