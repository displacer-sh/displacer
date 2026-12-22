package provision

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"text/template"
	"time"
	"unicode"

	"displacer.sh/displacer/internal/selfupdate"
	"displacer.sh/displacer/internal/trust"
)

// Formats UserData renders.
const (
	// FormatCloudInit is #cloud-config user-data for a new VM.
	FormatCloudInit = "cloud-init"
	// FormatScript is a shell script with the same steps, run as root on
	// a Linux server that already exists.
	FormatScript = "script"
)

// templates holds the user-data's pages and the files they write.
//
//go:embed templates
var templates embed.FS

// tmpl is every template under templates, with the helpers they use.
var tmpl = template.Must(template.New("").Funcs(template.FuncMap{
	"indent": indent,
	"join":   strings.Join,
	"sh":     shQuote,
	"q":      yamlQuote,
}).ParseFS(templates, "templates/*"))

// Options are what the user-data says: who the server becomes, how it
// reaches the hub, and where its displacer comes from.
type Options struct {
	// Name is the machine's name in its team.
	Name string
	// Team is the team's name. It appears only in comments.
	Team string
	// Credential is the server's join credential.
	Credential Credential
	// Hub is the hub's host:port, as the server reaches it.
	Hub string
	// HubToken is the hub's one-time token for Name, or with
	// SharedHubToken, its shared token.
	HubToken string
	// SharedHubToken says HubToken is the hub's shared token rather than
	// one made for Name.
	SharedHubToken bool
	// HubFingerprint is the hub's certificate, so the server doesn't trust
	// whatever answers at Hub on first use.
	HubFingerprint string
	// UpdateURL is the release channel's signed manifest: the server
	// installs its platform's binary from it and keeps updating from it.
	UpdateURL string
	// BinaryURL, if set, is installed instead of the manifest's binary:
	// its minisign signature must be at BinaryURL + ".minisig". "{arch}"
	// in it becomes amd64 or arm64.
	BinaryURL string
	// Keys are the release keys a download must be signed by.
	Keys []ReleaseKey
	// EnvKeys are the keys DISPLACER_UPDATE_KEYS gives the agent: those
	// its binary doesn't have built in.
	EnvKeys []string
	// RebootWindow, if set, is the HH:MM (the server's local time) at which
	// it may reboot when a security update needs it. Empty means it never
	// reboots by itself, so its services aren't interrupted.
	RebootWindow string
}

// HubRole tells install.sh it sets up an agent, not a hub ([HubData]).
func (Options) HubRole() bool { return false }

// hexFingerprint is a certificate fingerprint as displacer prints it.
var hexFingerprint = regexp.MustCompile(`^[0-9a-f]{64}$`)

// rebootWindow is what RebootWindow may hold: a 24-hour HH:MM.
var rebootWindow = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// envSafe is what a value written unquoted into the env file may hold, so
// that godotenv and systemd read it the same.
var envSafe = regexp.MustCompile(`^[A-Za-z0-9._:/?&=%+,@~\[\]-]*$`)

// check refuses options that would make a server that can't join.
func (o Options) check() error {
	var errs []error
	if !trust.ValidMachineName(o.Name) {
		errs = append(errs, fmt.Errorf("machine name %q is not valid", o.Name))
	}
	if o.Hub == "" {
		errs = append(errs, errors.New("no hub: a new server joins through one"))
	}
	if o.UpdateURL == "" && o.BinaryURL == "" {
		errs = append(errs, errors.New("no release to install: give a release channel or a binary URL"))
	}
	if len(o.Keys) == 0 {
		errs = append(errs, errors.New("no release key to check the download against"))
	}
	if o.HubFingerprint != "" && !hexFingerprint.MatchString(o.HubFingerprint) {
		errs = append(errs, fmt.Errorf("hub fingerprint %q isn't 64 hex digits", o.HubFingerprint))
	}
	if o.RebootWindow != "" && !rebootWindow.MatchString(o.RebootWindow) {
		errs = append(errs, fmt.Errorf("reboot window %q isn't a 24-hour time like 03:30", o.RebootWindow))
	}
	for name, v := range map[string]string{"hub": o.Hub, "hub token": o.HubToken, "release channel": o.UpdateURL,
		"release keys": strings.Join(o.EnvKeys, ",")} {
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

// UserData renders the user-data in format: FormatCloudInit or
// FormatScript. It first refuses options that would make a server that
// can't join, reporting every problem at once. The result holds the
// credential's code in the clear, so treat it as a secret until the
// server has joined.
func UserData(o Options, format string) ([]byte, error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	o.Team = oneLine(o.Team)
	var page string
	switch format {
	case FormatCloudInit:
		page = "cloud-init.yaml"
	case FormatScript:
		page = "setup.sh"
	default:
		return nil, fmt.Errorf("format %q: want %s or %s", format, FormatCloudInit, FormatScript)
	}
	data := struct {
		Options
		Credential, ExpiresText, EnvFile, Unit, DockerUnit, Install string
	}{Options: o, Credential: o.Credential.String(),
		ExpiresText: o.Credential.Expires.UTC().Format(time.RFC3339)}
	var err error
	for _, part := range []struct {
		dst  *string
		name string
	}{{&data.EnvFile, "agent.env"}, {&data.Unit, "agent.service"}, {&data.DockerUnit, "docker.service"}, {&data.Install, "install.sh"}} {
		if *part.dst, err = render(part.name, data); err != nil {
			return nil, err
		}
	}
	out, err := render(page, data)
	return []byte(out), err
}

// render executes the template called name with data.
func render(name string, data any) (string, error) {
	var b bytes.Buffer
	if err := tmpl.ExecuteTemplate(&b, name, data); err != nil {
		return "", fmt.Errorf("provision: %s: %w", name, err)
	}
	return b.String(), nil
}

// indent puts n spaces before each line of s that isn't empty, for a YAML
// block, and drops s's final newline.
func indent(n int, s string) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = pad + l
		}
	}
	return strings.Join(lines, "\n")
}

// oneLine is s with anything that isn't printable dropped, for a comment.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}

// shQuote quotes s for a POSIX shell.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
