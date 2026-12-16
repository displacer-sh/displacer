package cli

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"aead.dev/minisign"
	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/provision"
	"displacer.sh/displacer/internal/release"
	"displacer.sh/displacer/internal/version"
)

// newMachineOpts are `machine new`'s flags.
type newMachineOpts struct {
	tags              []string
	expires           time.Duration
	format, out, hub  string
	updateURL, binURL string
	keyFiles          []string
	rebootWindow      string
	sharedHubToken    bool
	image, pullSecret string
	noBuilds          bool
}

// newMachineNewCmd is `displacer machine new`, which sets up a server with
// no SSH: the user-data it writes installs and starts an agent that joins
// the team through the hub with a one-time credential.
func newMachineNewCmd(e *env) *cobra.Command {
	var o newMachineOpts
	cmd := &cobra.Command{
		Use:   "new NAME",
		Short: "Make what sets up a new server or cluster as a team machine",
		Long: `Make user-data that turns a new server into machine NAME of your team, with
no SSH and no inbound port. Paste it into a VM's "user data" field, or pass it
to doctl or Terraform. The server installs displacer from its signed release
(it checks the minisign signature first), connects out to your hub and waits.
Your laptop's daemon adds it as soon as it shows up there.

With no SSH, nobody patches the server by hand, so it installs its OS's
security updates by itself (unattended-upgrades, or dnf-automatic). It
doesn't reboot for them unless --reboot-window gives a time it may.

The user-data holds a one-time join credential for NAME. It works once and
expires after 24 hours (--expires). Until the server uses it, anyone who
reads it could join a server of their own as NAME. Keep it out of shared
files. displacer machine cancel NAME revokes it.

This laptop must have joined a hub (displacer hub join). The release comes
from $DISPLACER_UPDATE_URL or --update-url, and must be signed by a key this
build trusts, $DISPLACER_UPDATE_KEYS or a --release-key file.

  displacer machine new gpu --tag gpu > user-data.yaml
  doctl compute droplet create gpu --image ubuntu-24-04-x64 --size s-2vcpu-4gb \
      --region nyc3 --user-data-file user-data.yaml
  displacer machine new box --format script -o setup.sh   # then sudo sh setup.sh there

For a Kubernetes cluster, --format kubernetes makes a manifest instead. The
agent runs in the cluster, connects out to your hub, and runs each project
instance in a namespace of its own. Its image is this version's release
image unless --image names another, such as a copy in your own registry:

  displacer machine new dev-cluster --format kubernetes | kubectl apply -f -
  displacer machine new dev-cluster --format kubernetes \
      --image registry.example.com/mirror/displacer:0.3.0 | kubectl apply -f -`,
		Args: cobra.ExactArgs(1),
		PreRun: func(cmd *cobra.Command, _ []string) {
			defaultString(cmd, "update-url", &o.updateURL, e.cfg.Update.URL)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return newMachine(cmd.Context(), e, args[0], o)
		},
	}
	f := cmd.Flags()
	f.StringArrayVar(&o.tags, "tag", nil, "a tag the machine joins with, e.g. env:dev (repeat)")
	f.DurationVar(&o.expires, "expires", 24*time.Hour, "how long the join credential works, from 1m to 168h")
	f.StringVar(&o.format, "format", provision.FormatCloudInit, "cloud-init; script for a shell script to run as root on an existing server; or kubernetes for a manifest to apply to a cluster")
	f.StringVarP(&o.out, "output", "o", "", "write it to this file (mode 600) instead of stdout")
	f.StringVar(&o.hub, "hub-addr", "", "the hub's HOST:PORT as the new server reaches it (default: the address this laptop joined)")
	f.StringVar(&o.updateURL, "update-url", "", "the release channel's manifest the server installs from and updates from (default $DISPLACER_UPDATE_URL)")
	f.StringVar(&o.binURL, "binary-url", "", "for testing: install this binary instead; its signature must be at URL.minisig ({arch} becomes amd64 or arm64)")
	f.StringArrayVar(&o.keyFiles, "release-key", nil, "a minisign public key file (.pub) the release must be signed by, besides the built-in ones (repeat)")
	f.BoolVar(&o.sharedHubToken, "shared-hub-token", false, "for a hub too old to make one-time tokens: put its shared token in the user-data instead")
	f.StringVar(&o.image, "image", "", "with --format kubernetes: the agent's container image (default: this version's, "+provision.AgentImage+":VERSION)")
	f.StringVar(&o.pullSecret, "pull-secret", "", "with --format kubernetes: a Secret in displacer-system the agent's pod pulls --image with")
	f.BoolVar(&o.noBuilds, "no-builds", false, "with --format kubernetes: no BuildKit or build registry, for nodes without user namespaces (EKS Auto Mode); services run from their images")
	f.StringVar(&o.rebootWindow, "reboot-window", "", "HH:MM in the server's time zone when it may reboot if a security update needs it (default: never by itself)")
	return cmd
}

// newMachine makes the credential through the daemon and writes the
// user-data. If the user-data can't be made, the credential is cancelled.
func newMachine(ctx context.Context, e *env, name string, o newMachineOpts) error {
	render, err := machineRenderer(e, o)
	if err != nil {
		return err
	}
	cl, err := e.ensured()
	if err != nil {
		return err
	}
	nm, err := cl.NewMachine(ctx, daemon.NewMachineRequest{Name: name, Expires: o.expires, Tags: o.tags,
		SharedHubToken: o.sharedHubToken})
	if err != nil {
		return err
	}
	cred, err := provision.Parse(nm.Credential)
	if err != nil {
		return err
	}
	po := provision.Options{Name: name, Team: nm.Team, Credential: cred, Hub: nm.Hub, HubToken: nm.HubToken,
		SharedHubToken: nm.SharedHubToken, HubFingerprint: nm.HubFingerprint,
		UpdateURL: o.updateURL, BinaryURL: o.binURL, RebootWindow: o.rebootWindow}
	if nm.SharedHubToken {
		fmt.Fprintln(os.Stderr, "warning: the user-data holds the hub's shared token, readable on the server for its life; "+
			"update the hub so it makes one-time tokens")
	}
	if o.hub != "" {
		po.Hub = o.hub
	} else if loopbackAddr(po.Hub) {
		fmt.Fprintf(os.Stderr, "warning: this laptop joined the hub at %s, which a new server can't reach; "+
			"pass --hub-addr with the address it can\n", po.Hub)
	}
	out, err := render(po)
	if err == nil {
		err = writeUserData(o.out, out)
	}
	if err != nil {
		if cerr := cl.CancelPending(ctx, name); cerr != nil {
			e.log.Warn("cancel the unused credential", "machine", name, "err", cerr)
		}
		if o.format != provision.FormatKubernetes && o.updateURL == "" && o.binURL == "" {
			err = fmt.Errorf("%w\nname the release channel with --update-url or DISPLACER_UPDATE_URL", err)
		}
		return err
	}
	where := "the user-data above"
	if o.out != "" {
		where = o.out
	}
	if o.format == provision.FormatKubernetes {
		fmt.Fprintf(os.Stderr, "\nmachine %s is pending. Apply the manifest to a cluster before %s.\n"+
			"Your laptop's daemon adds it once its agent reaches the hub (`displacer machine ls` shows it).\n"+
			"`displacer machine cancel %s` revokes the credential.\n",
			name, nm.Expires.Local().Format("Jan 2 15:04"), name)
		return nil
	}
	fmt.Fprintf(os.Stderr, "\nmachine %s is pending. Start a server with %s before %s.\n"+
		"Your laptop's daemon adds it once it reaches the hub (`displacer machine ls` shows it).\n"+
		"`displacer machine cancel %s` revokes the credential.\n",
		name, where, nm.Expires.Local().Format("Jan 2 15:04"), name)
	return nil
}

// machineRenderer returns what writes machine new's output in o.format,
// checking first what that format needs from this laptop: release keys
// for a server that installs displacer, an image for a cluster.
func machineRenderer(e *env, o newMachineOpts) (func(provision.Options) ([]byte, error), error) {
	if o.format == provision.FormatKubernetes {
		image := o.image
		if image == "" {
			var err error
			if image, err = provision.ReleaseImage(version.Version); err != nil {
				return nil, err
			}
		}
		return func(po provision.Options) ([]byte, error) {
			return provision.Kubernetes(po, provision.Kube{Image: image, PullSecret: o.pullSecret, UpdateURL: o.updateURL, NoBuilds: o.noBuilds})
		}, nil
	}
	if o.image != "" || o.pullSecret != "" || o.noBuilds {
		return nil, fmt.Errorf("--image, --pull-secret and --no-builds are for --format %s: a server installs the signed release", provision.FormatKubernetes)
	}
	keys, envKeys, err := releaseKeys(e.cfg.Update.Keys, o.keyFiles)
	if err != nil {
		return nil, err
	}
	return func(po provision.Options) ([]byte, error) {
		po.Keys, po.EnvKeys = keys, envKeys
		return provision.UserData(po, o.format)
	}, nil
}

// releaseKeys is every key a release may be signed by (built in, from the
// settings, and from files), for the setup script, and the ones the
// agent's own build doesn't have, for its env file.
func releaseKeys(settings, files []string) ([]provision.ReleaseKey, []string, error) {
	extra := append([]string(nil), settings...)
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, err
		}
		k, err := release.ParseKey(string(b))
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", path, err)
		}
		extra = append(extra, k.String())
	}
	all, err := release.TrustedKeys(extra)
	if err != nil {
		return nil, nil, err
	}
	if len(all) == 0 {
		return nil, nil, fmt.Errorf("no release key to check the server's download against: " +
			"pass --release-key FILE (a minisign .pub) or set DISPLACER_UPDATE_KEYS")
	}
	seen := map[uint64]bool{}
	var keys []provision.ReleaseKey
	for _, k := range all {
		if seen[k.ID()] {
			continue
		}
		seen[k.ID()] = true
		rk, err := provision.NewReleaseKey(k)
		if err != nil {
			return nil, nil, err
		}
		keys = append(keys, rk)
	}
	envKeys, err := release.ParseKeys(strings.Join(extra, ","))
	if err != nil {
		return nil, nil, err
	}
	return keys, keyLines(envKeys), nil
}

// keyLines is each key once, as a .pub file's key line.
func keyLines(keys []minisign.PublicKey) []string {
	seen := map[uint64]bool{}
	var out []string
	for _, k := range keys {
		if !seen[k.ID()] {
			seen[k.ID()] = true
			out = append(out, k.String())
		}
	}
	return out
}

// loopbackAddr reports whether host:port names this machine's loopback.
func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// writeUserData writes b to path (mode 600: it holds the credential), or
// to stdout when path is empty.
func writeUserData(path string, b []byte) error {
	if path == "" {
		_, err := os.Stdout.Write(b)
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil { // a file that was there keeps its mode otherwise
		_ = f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func newMachineCancelCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "cancel NAME",
		Short: "Revoke the join credential that machine new made",
		Long: `Revoke the join credential displacer machine new made for NAME. A server
that starts with it afterwards waits on the hub and is never added. It also
drops a waiting displacer machine add offer for NAME.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			_ = cl.MachineCancel(cmd.Context(), args[0])
			if err := cl.CancelPending(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Printf("revoked the join credential for %s\n", args[0])
			return nil
		},
	}
}
