package cli

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/joho/godotenv"
	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/trust"
)

// newEnvCmd is `displacer env`: environments, sets of variables and
// secrets sealed end to end to the machines and devices that may run them.
// Values are read from arguments or a dotenv file, and printed only with
// --reveal.
func newEnvCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "env",
		Short: "Manage your team's environments and their secrets",
		Long: `An environment is a named set of variables and secrets, such as dev. It is
encrypted to the machines it may run on, to the laptops of people the
policy lets run in it, and to admins. Whoever may run in an environment can
read its secrets: their containers get them.

A service runs with one when .displacer.yaml names it (environment: dev).

With no subcommand, env lists your team's environments.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return listEnvs(cmd, e) },
	}
	ls := &cobra.Command{
		Use:   "ls",
		Short: "List environments",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return listEnvs(cmd, e) },
	}
	cmd.AddCommand(ls, newEnvShowCmd(e), newEnvSetCmd(e), newEnvUnsetCmd(e))
	return cmd
}

// listEnvs prints the team's environments as a table.
func listEnvs(cmd *cobra.Command, e *env) error {
	cl, err := e.ensured()
	if err != nil {
		return err
	}
	envs, err := cl.Envs(cmd.Context())
	if err != nil {
		return err
	}
	if len(envs) == 0 {
		fmt.Println("no environments; `displacer env set NAME KEY=VALUE` makes one")
		return nil
	}
	t := newTable("NAME", "MACHINES", "LAPTOPS", "RECIPIENTS", "VERSION")
	for _, v := range envs {
		machines := "every machine"
		if len(v.MachineTags) > 0 {
			machines = "tagged " + strings.Join(v.MachineTags, ", ")
		}
		t.row(v.Name, machines, yesNo(v.Laptops), len(v.Recipients), v.Version)
	}
	return t.flush()
}

// yesNo is b as a table's cell.
func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func newEnvShowCmd(e *env) *cobra.Command {
	var reveal bool
	cmd := &cobra.Command{
		Use:   "show NAME",
		Short: "Show an environment's variables (values with --reveal)",
		Long: `Print the names of an environment's variables, one a line. With --reveal,
print NAME=VALUE lines instead.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			v, err := cl.Env(cmd.Context(), args[0], reveal)
			if err != nil {
				return err
			}
			for _, n := range v.Names {
				if reveal {
					fmt.Printf("%s=%s\n", n, v.Values[n])
				} else {
					fmt.Println(n)
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&reveal, "reveal", false, "print the values too")
	return cmd
}

func newEnvSetCmd(e *env) *cobra.Command {
	var in daemon.EnvRequest
	var fromFile string
	var tags []string
	var laptops bool
	cmd := &cobra.Command{
		Use:   "set NAME [KEY=VALUE...] [--from-file FILE]",
		Short: "Set variables in an environment, making it if needed",
		Long: `Set variables in an environment, making it if it's new. A new environment
runs on every machine unless --tag names the machine tags it runs on, and on
laptops unless --laptops=false. Given on an existing environment, --tag and
--laptops change where it runs. Values are never printed.

  displacer env set dev STRIPE_KEY=sk_test_…
  displacer env set dev --from-file .env.dev --tag env:dev`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.Name, in.Set = args[0], map[string]string{}
			if fromFile != "" {
				vals, err := godotenv.Read(fromFile)
				if err != nil {
					return err
				}
				maps.Copy(in.Set, vals)
			}
			for i, kv := range args[1:] {
				k, v, ok := strings.Cut(kv, "=")
				if !ok || k == "" {
					return fmt.Errorf("argument %d isn't KEY=VALUE", i+2)
				}
				in.Set[k] = v
			}
			if cmd.Flags().Changed("tag") {
				in.Tags = &tags
			}
			if cmd.Flags().Changed("laptops") {
				in.Laptops = &laptops
			}
			return setEnv(cmd, e, in)
		},
	}
	cmd.Flags().StringVar(&fromFile, "from-file", "", "read KEY=VALUE lines from a dotenv file")
	cmd.Flags().StringArrayVar(&tags, "tag", nil, "machine tags it runs on (repeat); none means every machine")
	cmd.Flags().BoolVar(&laptops, "laptops", true, "members' laptops may run it")
	return cmd
}

func newEnvUnsetCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "unset NAME KEY...",
		Short: "Remove variables from an environment",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return setEnv(cmd, e, daemon.EnvRequest{Name: args[0], Unset: args[1:]})
		},
	}
}

// setEnv sends in to the daemon, which seals the environment's new
// version, and says what it made.
func setEnv(cmd *cobra.Command, e *env, in daemon.EnvRequest) error {
	cl, err := e.ensured()
	if err != nil {
		return err
	}
	v, err := cl.SetEnv(cmd.Context(), in)
	if err != nil {
		return err
	}
	ms, err := cl.Machines(cmd.Context())
	if err != nil {
		ms = nil
	}
	fmt.Println(sealedLine(v, ms))
	return nil
}

// sealedLine says which machines environment v reaches by name, and how
// many other keys (laptops, admins) it's sealed to. When its tags match
// no machine yet it says so: it reaches one once one is added or tagged.
func sealedLine(v trust.Env, ms []daemon.MachineView) string {
	var names []string
	for _, m := range ms {
		if slices.Contains(v.Recipients, m.Key) {
			names = append(names, m.Name)
		}
	}
	others := len(v.Recipients) - len(names)
	line := fmt.Sprintf("environment %s is at version %d", v.Name, v.Version)
	switch {
	case len(names) > 0:
		line += ", sealed to machines " + strings.Join(names, ", ") + fmt.Sprintf(" and %d other keys (laptops and admins)", others)
	case len(v.MachineTags) > 0:
		line += fmt.Sprintf(", sealed to %d laptop and admin keys.\nNo machine is tagged %s yet: one gets it when it's added or tagged",
			others, strings.Join(v.MachineTags, " or "))
	default:
		line += fmt.Sprintf(", sealed to %d laptop and admin keys. No machine is in the team yet: each gets it when it's added", others)
	}
	return line
}
