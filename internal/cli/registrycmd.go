package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/registry"
)

// newRegistryCmd is `displacer registry`: a team's registry logins. Each
// is an environment named registry.<name> holding the registry, user name
// and password, sealed to the machines that pull with it and never to
// laptops: a laptop pulls with its own docker login.
func newRegistryCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "registry",
		Short: "Manage the logins your team's servers pull private images with",
		Long: `A registry login lets your team's servers pull private images: a robot
account or read-only token for ghcr.io/acme, an ECR repository, a Harbor
project. It is an environment named registry.<name>, encrypted to the
servers that pull with it and to admins. Laptops pull with your own
` + "`docker login`" + ` instead.

A server uses a login for anyone the team's policy lets run in its
environment: owners and admins always, members where a grant names it.
When several cover an image, the most specific REGISTRY wins.

A server can also pull with logins of its own: DISPLACER_REGISTRY_CONFIG on the
agent names a docker config directory.

With no subcommand, registry lists your team's registry logins.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return listRegistries(cmd, e) },
	}
	ls := &cobra.Command{
		Use:   "ls",
		Short: "List registry logins",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return listRegistries(cmd, e) },
	}
	cmd.AddCommand(ls, newRegistryAddCmd(e))
	return cmd
}

// listRegistries prints the team's registry logins as a table.
func listRegistries(cmd *cobra.Command, e *env) error {
	cl, err := e.ensured()
	if err != nil {
		return err
	}
	envs, err := cl.Envs(cmd.Context())
	if err != nil {
		return err
	}
	t := newTable("NAME", "ENVIRONMENT", "MACHINES", "VERSION")
	n := 0
	for _, v := range envs {
		if !registry.IsEnv(v.Name) {
			continue
		}
		n++
		machines := "every machine"
		if len(v.MachineTags) > 0 {
			machines = "tagged " + strings.Join(v.MachineTags, ", ")
		}
		t.row(strings.TrimPrefix(v.Name, registry.EnvPrefix), v.Name, machines, v.Version)
	}
	if n == 0 {
		fmt.Println("no registry logins; `displacer registry add NAME REGISTRY --username USER` makes one")
		return nil
	}
	return t.flush()
}

func newRegistryAddCmd(e *env) *cobra.Command {
	var user string
	var tags []string
	var push, aws bool
	cmd := &cobra.Command{
		Use:   "add NAME REGISTRY (--username USER | --aws)",
		Short: "Add or replace a registry login",
		Long: `Add a registry login, or replace one. REGISTRY is the host the login is
for, or a host and a path prefix. The password or token is read from
stdin, or asked for when stdin is a terminal. It is never printed.

  displacer registry add acme ghcr.io/acme --username acme-bot < token
  displacer registry add hub docker.io/acme --username acme-bot < token

An Amazon ECR login holds no secret. With --aws, each server gets ECR
passwords with the AWS credentials it already has: an EC2 instance role,
EKS Pod Identity or IRSA, an ECS task role, or IAM Roles Anywhere off AWS.
Its role needs ecr:GetAuthorizationToken and pull access to the
repositories. displacer never stores or moves an AWS credential.

  displacer registry add ecr 123456789012.dkr.ecr.us-east-1.amazonaws.com --aws --tag cloud:aws

With --push, services built from source on a Kubernetes agent go to
REGISTRY/displacer/<owner>/ with this login, instead of the registry inside
the cluster, and pods pull them from there. The login then needs write
access, and delete access for the agent to remove builds a newer one
replaced (on GHCR, a token with write:packages and delete:packages).
Docker agents keep building on the server.

  displacer registry add builds ghcr.io/acme --username acme-bot --push < token`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			prefix := strings.TrimSuffix(args[1], "/")
			if _, err := registry.Repo(prefix + "/x"); err != nil {
				return fmt.Errorf("%q isn't a registry host or prefix: %w", args[1], err)
			}
			_, isECR := registry.ECRRegion(prefix)
			switch {
			case user != "" && aws:
				return errors.New("give --username or --aws, not both")
			case aws && !isECR:
				return fmt.Errorf("--aws is for Amazon ECR, and %s isn't an ECR registry (ACCOUNT.dkr.ecr.REGION.amazonaws.com)", args[1])
			case isECR && !aws:
				return errors.New("ECR passwords end after 12 hours: use --aws, and give each server an IAM role that may pull")
			case user == "" && !aws:
				return errors.New("--username is required")
			}
			// A login replaced with the other kind loses the old kind's keys.
			set := map[string]string{registry.KeyRegistry: args[1], registry.KeyPush: strconv.FormatBool(push)}
			unset := []string{registry.KeyUsername, registry.KeyPassword}
			if aws {
				set[registry.KeyAuth] = registry.AuthAWS
			} else {
				pw, err := readSecret(cmd, "password or token for "+args[1]+": ")
				if err != nil {
					return err
				}
				set[registry.KeyUsername], set[registry.KeyPassword] = user, pw
				unset = []string{registry.KeyAuth}
			}
			off := false
			in := daemon.EnvRequest{Name: registry.EnvPrefix + args[0], Laptops: &off, Set: set, Unset: unset}
			if cmd.Flags().Changed("tag") {
				in.Tags = &tags
			}
			return setEnv(cmd, e, in)
		},
	}
	cmd.Flags().StringVar(&user, "username", "", "the login's user name")
	cmd.Flags().BoolVar(&aws, "aws", false, "for Amazon ECR: pull with each server's own AWS credentials")
	cmd.Flags().StringArrayVar(&tags, "tag", nil, "machine tags that pull with it (repeat); none means every machine")
	cmd.Flags().BoolVar(&push, "push", false, "push builds on Kubernetes agents here (needs write access)")
	return cmd
}

// readSecret reads one line from stdin, asking without echo when stdin
// is a terminal.
func readSecret(cmd *cobra.Command, prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		_, _ = fmt.Fprint(cmd.ErrOrStderr(), prompt)
		b, err := term.ReadPassword(fd)
		_, _ = fmt.Fprintln(cmd.ErrOrStderr())
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no password on stdin")
	}
	if s := strings.TrimSpace(line); s != "" {
		return s, nil
	}
	return "", errors.New("the password is empty")
}
