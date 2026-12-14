package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/defaults"
	"displacer.sh/displacer/internal/instance"
)

// checkout loads this checkout's project (the compose file found in this
// directory when file is ""), and the base's directory, where the user's
// roles live: a worktree shares its base's.
func checkout(file string) (instance.Identity, *compose.Project, string, error) {
	var err error
	if file == "" {
		if file, err = compose.FindFile("."); err != nil {
			return instance.Identity{}, nil, "", err
		}
	}
	ident, proj, err := instance.Resolve(file)
	if err != nil {
		return instance.Identity{}, nil, "", err
	}
	return ident, proj, filepath.Dir(ident.BaseFile), nil
}

// saveDefault writes where svc runs now to the instance's checkout's
// .displacer.yaml (`shift --save`), as a role.
func saveDefault(ctx context.Context, cl *daemon.Client, project, svc string) error {
	st, err := cl.Status(ctx, project)
	if err != nil {
		return err
	}
	ident, _, err := instance.Resolve(st.ComposeFile)
	if err != nil {
		return err
	}
	roles, err := defaults.LoadRoles(filepath.Dir(ident.BaseFile))
	if err != nil {
		return err
	}
	node := ""
	for _, s := range st.Services {
		if s.Service == svc {
			node = s.Placement
		}
	}
	if node == "" {
		return fmt.Errorf("no service %q", svc)
	}
	f, err := defaults.Load(st.Dir)
	if err != nil {
		return err
	}
	if f == nil {
		f = &defaults.File{Services: map[string]string{}}
	}
	pl := asRole(node, st.LocalNode, st.RemoteNode, roles)
	f.Services[svc] = pl
	if err := defaults.Write(st.Dir, f); err != nil {
		return err
	}
	fmt.Printf("%s: %s in %s; commit it to keep it with the branch\n", svc, pl, defaults.Path(st.Dir))
	if pl == node && pl != defaults.Local && pl != defaults.Remote && roles[pl] == "" {
		fmt.Printf("note: %s is a role named after your server; teammates map it with `displacer role %s AGENT`\n", pl, pl)
	}
	return nil
}

// asRole is a node as the committed file says it: local, remote, a role
// that maps to it, or its own name as a role.
func asRole(node, local, remote string, roles defaults.Roles) string {
	switch node {
	case local:
		return defaults.Local
	case remote:
		return defaults.Remote
	}
	for _, r := range sortedRoles(roles) {
		if r != defaults.Remote && roles[r] == node {
			return r
		}
	}
	return node
}

func newRoleCmd(e *env) *cobra.Command {
	var file string
	var unset bool
	cmd := &cobra.Command{
		Use:   "role NAME [MACHINE]",
		Short: "Map a role to one of your servers",
		Long: `Map a role from .displacer.yaml to one of your team's machines. remote is a
role too. It picks your default server when you have several. The mapping
is yours and isn't committed. It applies the next time the project comes up.
Use displacer shift to move a running service.

Without MACHINE, print your mappings. MACHINE is a team machine's name or
address.

  displacer role gpu box-7
  displacer role remote devbox
  displacer role gpu --unset`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, _, baseDir, err := checkout(file)
			if err != nil {
				return err
			}
			role := args[0]
			if !defaults.ValidName(role) || role == defaults.Local {
				return fmt.Errorf("role %q: want lowercase letters, digits and dashes, not local", role)
			}
			roles, err := defaults.LoadRoles(baseDir)
			if err != nil {
				return err
			}
			switch {
			case unset:
				delete(roles, role)
			case len(args) < 2:
				for _, r := range sortedRoles(roles) {
					fmt.Printf("%s → %s\n", r, roles[r])
				}
				if _, ok := roles[role]; !ok {
					return errors.New(role + " isn't mapped; name the machine")
				}
				return nil
			default:
				name, err := e.findMachine(cmd.Context(), args[1])
				if err != nil {
					return err
				}
				roles[role] = name
			}
			if err := defaults.SaveRoles(baseDir, roles); err != nil {
				return err
			}
			if unset {
				fmt.Printf("%s is no longer mapped\n", role)
			} else {
				fmt.Printf("%s → %s (yours, not committed)\n", role, roles[role])
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "compose file (default compose.yaml, compose.yml or docker-compose.yml)")
	cmd.Flags().BoolVar(&unset, "unset", false, "remove the mapping")
	return cmd
}

// warnUnkept warns about data stores whose data dies with their container.
func warnUnkept(p *compose.Project) {
	for _, u := range defaults.UnkeptStores(p) {
		fmt.Fprintln(os.Stderr, u.Warning())
	}
}
