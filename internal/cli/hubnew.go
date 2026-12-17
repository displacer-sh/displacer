package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/provision"
)

// hubNewOpts are `hub new`'s flags.
type hubNewOpts struct {
	format, out       string
	updateURL, binURL string
	keyFiles          []string
	rebootWindow      string
}

// newHubNewCmd is `displacer hub new`, which sets up a hub with no SSH: the
// user-data it writes installs the signed release and starts a hub with a
// token made here, so this laptop can join it as soon as it's up.
func newHubNewCmd(e *env) *cobra.Command {
	var o hubNewOpts
	cmd := &cobra.Command{
		Use:   "new",
		Short: "Make what sets up a new server as a hub",
		Long: `Make user-data that turns a new server into a hub, with no SSH. Paste it
into a VM's "user data" field, or pass it to doctl or Terraform. The server
installs displacer from its signed release (it checks the minisign signature
first), starts the hub and keeps it updated from the release channel. Open
TCP 7443 and UDP 3478 to it and nothing else. The smallest VM is enough.

The token is made here and printed with the command that joins the hub once
it's up. The hub proves it holds the token when you join, so nothing that
answers at its address in its place can pass for it.

With no SSH, nobody patches the server by hand, so it installs its OS's
security updates by itself. It doesn't reboot for them unless
--reboot-window gives a time it may.

The user-data holds the token. Anyone who reads it can join the hub (not
your team), so keep it out of shared files.

  displacer hub new -o hub.yaml
  doctl compute droplet create hub --image ubuntu-24-04-x64 --size s-1vcpu-512mb-10gb \
      --region nyc3 --user-data-file hub.yaml
  displacer hub join HOST:7443 TOKEN

The release comes from $DISPLACER_UPDATE_URL or --update-url, and must be
signed by a key this build trusts, $DISPLACER_UPDATE_KEYS or a --release-key
file.`,
		Args: cobra.NoArgs,
		PreRun: func(cmd *cobra.Command, _ []string) {
			defaultString(cmd, "update-url", &o.updateURL, e.cfg.Update.URL)
		},
		RunE: func(_ *cobra.Command, _ []string) error {
			return newHub(e, o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.format, "format", provision.FormatCloudInit, "cloud-init, or script for a shell script to run as root on an existing server")
	f.StringVarP(&o.out, "output", "o", "", "write it to this file (mode 600) instead of stdout")
	f.StringVar(&o.updateURL, "update-url", "", "the release channel's manifest the server installs from and updates from (default $DISPLACER_UPDATE_URL)")
	f.StringVar(&o.binURL, "binary-url", "", "for testing: install this binary instead; its signature must be at URL.minisig ({arch} becomes amd64 or arm64)")
	f.StringArrayVar(&o.keyFiles, "release-key", nil, "a minisign public key file (.pub) the release must be signed by, besides the built-in ones (repeat)")
	f.StringVar(&o.rebootWindow, "reboot-window", "", "HH:MM in the server's time zone when it may reboot if a security update needs it (default: never by itself)")
	return cmd
}

// newHub writes a new hub's user-data and says how to join it.
func newHub(e *env, o hubNewOpts) error {
	keys, envKeys, err := releaseKeys(e.cfg.Update.Keys, o.keyFiles)
	if err != nil {
		return err
	}
	token := provision.NewHubToken()
	out, err := provision.HubUserData(provision.HubOptions{Token: token, UpdateURL: o.updateURL, BinaryURL: o.binURL,
		Keys: keys, EnvKeys: envKeys, RebootWindow: o.rebootWindow}, o.format)
	if err != nil {
		if o.updateURL == "" && o.binURL == "" {
			err = fmt.Errorf("%w\nname the release channel with --update-url or DISPLACER_UPDATE_URL", err)
		}
		return err
	}
	if err := writeUserData(o.out, out); err != nil {
		return err
	}
	where := "the user-data above"
	if o.out != "" {
		where = o.out
	}
	fmt.Fprintf(os.Stderr, "\nStart a server with %s and open TCP 7443 and UDP 3478 to it.\n"+
		"Once it's up, join it from this laptop with its address:\n\n"+
		"  displacer hub join HOST:7443 %s\n", where, token)
	return nil
}
