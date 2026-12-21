package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/daemon"
)

func newMachineCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "machine",
		Short: "Add, list, tag, drain, update and remove your team's machines",
		Long: `Manage your team's machines: the servers whose agents run services for the
team's devices. Add one whose agent is running with machine add, or set up a
new server with machine new.

With no subcommand, machine lists them.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return listMachines(cmd, e) },
	}
	ls := &cobra.Command{
		Use:   "ls",
		Short: "List your team's machines",
		Long: `List your team's machines: their tags, the daemon's link to each, and their
address. Machines that machine new made and that haven't joined yet show
as pending.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return listMachines(cmd, e) },
	}
	tag := &cobra.Command{
		Use:   "tag NAME [TAG...]",
		Short: "Replace a machine's tags",
		Long: `Replace a machine's tags with TAGs. With none, it has no tags. Environments
and registry logins name the tags of the machines they run on.

  displacer machine tag gpu gpu env:dev`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			if err := cl.MachineTag(cmd.Context(), args[0], args[1:]); err != nil {
				return err
			}
			fmt.Printf("%s tagged %s\n", args[0], orDash(strings.Join(args[1:], ", ")))
			return nil
		},
	}
	addr := &cobra.Command{
		Use:   "addr NAME HOST[:PORT]|hub:NAME",
		Short: "Set where a team machine listens",
		Long: `Set where a team machine listens: HOST:PORT, or hub:NAME to reach it
through the hub this laptop joined. A machine that joined through the
control plane (displacer agent --join) has no address on this laptop until
it is set.

  displacer machine addr devbox devbox.local:7443
  displacer machine addr pg hub:pg`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			if err := cl.MachineAddr(cmd.Context(), args[0], args[1]); err != nil {
				return err
			}
			fmt.Printf("%s is at %s\n", args[0], args[1])
			return nil
		},
	}
	cmd.AddCommand(newMachineAddCmd(e), newMachineNewCmd(e), newMachineCancelCmd(e), ls, addr, tag,
		newMachineRmCmd(e), newMachineDrainCmd(e), newMachineUpdateCmd(e), newMachineLogsCmd(e), newMachineBenchCmd(e))
	return cmd
}

func newMachineAddCmd(e *env) *cobra.Command {
	var yes bool
	var tags []string
	cmd := &cobra.Command{
		Use:   "add NAME HOST[:PORT] CODE",
		Short: "Add a server to your team",
		Long: `Add a server whose agent waits to join a team. The agent printed a one-time
code and six words. This connects with the code and shows the words the
agent offers: add it only if they match.

  displacer machine add devbox devbox.local:7443 Zx8…
  displacer machine add gpu 10.0.0.7 Zx8… --tag gpu --tag env:dev`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			of, err := cl.MachineOffer(cmd.Context(), daemon.MachineOffer{Name: name, Addr: args[1], Code: args[2]})
			if err != nil {
				return err
			}
			fmt.Printf("%s shows these words:\n\n    %s\n\n", name, words(of.Words))
			if !yes && !confirm("Do they match the words its agent printed?") {
				_ = cl.MachineCancel(cmd.Context(), name)
				return errSilent
			}
			m, err := cl.MachineConfirm(cmd.Context(), name, tags)
			if err != nil {
				return err
			}
			fmt.Printf("added %s (%s), tagged %s\n", m.Name, m.Addr, orDash(strings.Join(m.Tags, ", ")))
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask (the words are printed anyway)")
	cmd.Flags().StringArrayVar(&tags, "tag", nil, "a tag, e.g. env:dev (repeat)")
	return cmd
}

func newMachineRmCmd(e *env) *cobra.Command {
	var yes, force bool
	cmd := &cobra.Command{
		Use:   "rm NAME",
		Short: "Remove a machine from your team",
		Long: `Remove a machine from your team. It stops taking anyone's certificate, and
its key and TLS certificate can never join the team again: to bring the server
back, start its agent with a new state directory and add it as a new machine.
It refuses while a service of a running project is placed there; move those
first, or pass --force.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if placed := placedOn(cmd, e, name); len(placed) > 0 && !force {
				return fmt.Errorf("these still run on %s: %s\nmove them first (`displacer shift SERVICE local`), or pass --force",
					name, strings.Join(placed, ", "))
			}
			if !yes && !confirm(fmt.Sprintf("Remove %s from the team?", name)) {
				return errSilent
			}
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			if err := cl.MachineRemove(cmd.Context(), name); err != nil {
				return err
			}
			fmt.Printf("removed %s from the team\n", name)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask")
	cmd.Flags().BoolVar(&force, "force", false, "remove it even though services are placed there")
	return cmd
}

// listMachines prints the team's machines, and the pending ones, as a
// table.
func listMachines(cmd *cobra.Command, e *env) error {
	cl, err := e.ensured()
	if err != nil {
		return err
	}
	ms, err := cl.Machines(cmd.Context())
	if err != nil {
		return err
	}
	pending, err := cl.PendingMachines(cmd.Context())
	if err != nil {
		return err
	}
	if len(ms) == 0 && len(pending) == 0 {
		fmt.Println("no machines; `displacer machine add` adds one, `displacer machine new` makes user-data for a new server")
		return nil
	}
	t := newTable("NAME", "TAGS", "CONNECTED", "ADDRESS")
	for _, m := range ms {
		conn := "no"
		if m.Connected {
			conn = "yes, " + m.Path
		}
		addr := m.Addr
		if addr == "" {
			addr = "through the hub"
		}
		t.row(m.Name, orDash(strings.Join(m.Tags, ", ")), conn, addr)
	}
	for _, p := range pending {
		t.row(p.Name, orDash(strings.Join(p.Tags, ", ")), pendingCell(p), "hub:"+p.Name)
	}
	if err := t.flush(); err != nil {
		return err
	}
	printPendingWhy(pending)
	if in, err := cl.Info(cmd.Context()); err == nil {
		printAddrWhy(in.Agents)
	}
	return nil
}

// pendingCell is a pending machine's state for a table.
func pendingCell(p daemon.PendingView) string {
	return "pending, until " + p.Expires.Local().Format("Jan 2 15:04")
}

// printPendingWhy says, under a table, why each pending machine isn't in
// yet, once the daemon has tried.
func printPendingWhy(pending []daemon.PendingView) {
	for _, p := range pending {
		if p.Why != "" {
			fmt.Printf("\n%s is pending: %s\n", p.Name, p.Why)
		}
	}
}
