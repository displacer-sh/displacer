package provision

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"displacer.sh/displacer/internal/selfupdate"
)

// HubOptions are what a hub's user-data says: its token and where its
// displacer comes from.
type HubOptions struct {
	// Token is the hub's shared token, which nodes join it with. NewHubToken
	// makes one.
	Token string
	// UpdateURL is the release channel's signed manifest: the server
	// installs its platform's binary from it and keeps updating from it.
	UpdateURL string
	// BinaryURL, if set, is installed instead of the manifest's binary, as
	// in [Options].
	BinaryURL string
	// Keys are the release keys a download must be signed by.
	Keys []ReleaseKey
	// EnvKeys are the keys DISPLACER_UPDATE_KEYS gives the hub: those its
	// binary doesn't have built in.
	EnvKeys []string
	// RebootWindow, if set, is the HH:MM at which the server may reboot
	// for a security update, as in [Options].
	RebootWindow string
}

// HubRole tells install.sh it sets up a hub.
func (HubOptions) HubRole() bool { return true }

// hubToken is what a hub's token looks like: 24 random bytes in hex, as the
// hub makes one itself.
var hubToken = regexp.MustCompile(`^[0-9a-f]{48}$`)

// NewHubToken makes a hub token as the hub would on its first start.
func NewHubToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

// check refuses options that would make a hub that can't start or update.
func (o HubOptions) check() error {
	var errs []error
	if !hubToken.MatchString(o.Token) {
		errs = append(errs, errors.New("the hub token isn't 48 hex digits"))
	}
	if o.UpdateURL == "" && o.BinaryURL == "" {
		errs = append(errs, errors.New("no release to install: give a release channel or a binary URL"))
	}
	if len(o.Keys) == 0 {
		errs = append(errs, errors.New("no release key to check the download against"))
	}
	if o.RebootWindow != "" && !rebootWindow.MatchString(o.RebootWindow) {
		errs = append(errs, fmt.Errorf("reboot window %q isn't a 24-hour time like 03:30", o.RebootWindow))
	}
	for name, v := range map[string]string{"release channel": o.UpdateURL, "release keys": strings.Join(o.EnvKeys, ",")} {
		if !envSafe.MatchString(v) {
			errs = append(errs, fmt.Errorf("the %s %q has characters an env file would need to quote", name, v))
		}
	}
	for name, u := range map[string]string{"release channel": o.UpdateURL, "binary URL": o.BinaryURL} {
		if u == "" {
			continue
		}
		if err := selfupdate.CheckURL(u); err != nil {
			errs = append(errs, fmt.Errorf("the %s: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// HubUserData renders a hub's user-data in format, FormatCloudInit or
// FormatScript. It writes the hub's token, its settings, the systemd unit
// deploy/linux has and the install script, which installs the signed
// release and starts the hub. The result holds the token in the clear.
func HubUserData(o HubOptions, format string) ([]byte, error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	var page string
	switch format {
	case FormatCloudInit:
		page = "hub-cloud-init.yaml"
	case FormatScript:
		page = "hub-setup.sh"
	default:
		return nil, fmt.Errorf("format %q: want %s or %s", format, FormatCloudInit, FormatScript)
	}
	data := struct {
		HubOptions
		EnvFile, Unit, Install string
	}{HubOptions: o}
	var err error
	for _, part := range []struct {
		dst  *string
		name string
	}{{&data.EnvFile, "hub.env"}, {&data.Unit, "hub.service"}, {&data.Install, "install.sh"}} {
		if *part.dst, err = render(part.name, data); err != nil {
			return nil, err
		}
	}
	out, err := render(page, data)
	return []byte(out), err
}
