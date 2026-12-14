package selfupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"aead.dev/minisign"

	"displacer.sh/displacer/internal/redact"
	"displacer.sh/displacer/internal/release"
	"displacer.sh/displacer/internal/version"
)

// Options is what an Updater needs. URL, Keys and StateDir are required.
// The rest default to this build and this process.
type Options struct {
	URL      string               // the channel's manifest; its signature is URL + ".minisig"
	Keys     []minisign.PublicKey // the release keys a manifest may be signed by
	StateDir string               // where update.json lives: the agent's --state
	Exe      string               // the binary to replace; default this process's, symlinks resolved
	Version  string               // default version.Version
	Proto    int                  // default release.Proto
	Platform string               // default release.Platform()
	Client   *http.Client         // default a client with a 10 minute timeout
	Log      *slog.Logger         // default discards
	// Preflight runs the downloaded binary before it's swapped in and
	// returns the version it reports. Default: `BIN agent update
	// --preflight`, which loads this agent's settings and prints its
	// version.
	Preflight func(ctx context.Context, bin string) (string, error)
}

// Updater checks a channel and installs what it offers.
type Updater struct {
	o      Options
	client *http.Client
	log    *slog.Logger

	mu   sync.Mutex // one check or install at a time: the timer's or a person's (Now)
	smu  sync.Mutex // guards last
	last Status
}

// New returns an Updater for o, or why o can't work.
func New(o Options) (*Updater, error) {
	if err := CheckURL(o.URL); err != nil {
		return nil, err
	}
	if len(o.Keys) == 0 {
		return nil, release.ErrNoKeys
	}
	if o.StateDir == "" {
		return nil, errors.New("selfupdate: no state directory")
	}
	if o.Exe == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("selfupdate: find this binary: %w", err)
		}
		if o.Exe, err = filepath.EvalSymlinks(exe); err != nil {
			return nil, fmt.Errorf("selfupdate: resolve %s: %w", exe, err)
		}
	}
	if o.Version == "" {
		o.Version = version.Version
	}
	if o.Proto == 0 {
		o.Proto = release.Proto
	}
	if o.Platform == "" {
		o.Platform = release.Platform()
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Preflight == nil {
		o.Preflight = preflight
	}
	c := o.Client
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Minute}
	}
	return &Updater{o: o, client: c, log: o.Log}, nil
}

// Plan is a verified release this agent should install.
type Plan struct {
	Manifest release.Manifest
	Artifact release.Artifact
	URL      string // the artifact's, resolved against the manifest's
}

// Check fetches and verifies the channel's manifest and decides on it. An
// error wrapping release.ErrUpToDate means there's nothing to do. Any other
// error is a refusal or a failure, and says which.
func (u *Updater) Check(ctx context.Context) (Plan, error) { return u.check(ctx, release.Ask{}) }

// check is [Updater.Check] for what a person asked ([release.Choose]). It
// notes what the channel offered for [Updater.Status] either way.
func (u *Updater) check(ctx context.Context, ask release.Ask) (Plan, error) {
	m, st, err := u.fetch(ctx)
	if err != nil {
		u.note(Status{Error: err.Error()})
		return Plan{}, err
	}
	here := release.Here{Version: u.o.Version, Proto: u.o.Proto, Platform: u.o.Platform, Bad: st.Bad}
	_, newer := release.Decide(m, here)
	u.note(Status{Offered: m.Version, Newer: newer == nil})
	a, err := release.Choose(m, here, ask)
	if err != nil {
		return Plan{Manifest: m}, err
	}
	url, err := resolve(u.o.URL, a.URL)
	if err != nil {
		return Plan{Manifest: m}, fmt.Errorf("%s's binary: %w", m.Version, err)
	}
	return Plan{Manifest: m, Artifact: a, URL: url}, nil
}

// fetch returns the channel's manifest, verified, and this agent's update
// state.
func (u *Updater) fetch(ctx context.Context) (release.Manifest, State, error) {
	u.log.Info("update: checking the channel", "url", redact.URL(u.o.URL), "version", u.o.Version)
	var body, sig bytes.Buffer
	if err := u.get(ctx, u.o.URL, maxManifest, &body); err != nil {
		return release.Manifest{}, State{}, fmt.Errorf("fetch the manifest: %w", err)
	}
	if err := u.get(ctx, u.o.URL+".minisig", maxSignature, &sig); err != nil {
		return release.Manifest{}, State{}, fmt.Errorf("fetch the manifest's signature: %w", err)
	}
	m, err := release.Verify(body.Bytes(), sig.Bytes(), u.o.Keys)
	if err != nil {
		return release.Manifest{}, State{}, err
	}
	u.log.Info("update: manifest verified", "offers", m.Version, "proto", m.Proto, "min_proto", m.MinProto, "issued", m.Issued)
	st, err := loadState(u.o.StateDir)
	if err != nil {
		return release.Manifest{}, State{}, err
	}
	return m, st, nil
}

// Apply downloads the plan's binary, checks its sha256, runs it once, and
// swaps it in for this one. It records the update as pending first, so the
// next start of the agent knows it's on trial. The running process keeps
// the old binary until it exits. The downloaded file is removed on the way
// out, which only matters on failure since the swap renames it. The downloaded file is removed on the way
// out, which only matters on failure since the swap renames it. The downloaded file is removed on the way
// out, which only matters on failure since the swap renames it.
func (u *Updater) Apply(ctx context.Context, p Plan) error {
	unlock, err := lock(u.o.StateDir)
	if err != nil {
		return err
	}
	defer unlock()
	to := p.Manifest.Version
	u.log.Info("update: downloading", "version", to, "url", redact.URL(p.URL), "size", p.Artifact.Size)
	tmp, err := u.download(ctx, p)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp) }()
	u.log.Info("update: sha256 matches; running the new binary once", "version", to, "sha256", p.Artifact.SHA256)
	got, err := u.o.Preflight(ctx, tmp)
	if err != nil {
		return fmt.Errorf("the new binary didn't run: %w", err)
	}
	if version.Compare(got, to) != 0 {
		return fmt.Errorf("the new binary says it's %q, not %s", got, to)
	}
	st, err := loadState(u.o.StateDir)
	if err != nil {
		return err
	}
	prev := u.o.Exe + ".prev"
	st.Pending = &Pending{From: u.o.Version, To: to, Exe: u.o.Exe, Prev: prev, At: time.Now().UTC()}
	if err := st.save(u.o.StateDir); err != nil {
		return err
	}
	if err := swap(u.o.Exe, prev, tmp); err != nil {
		st.Pending = nil
		if serr := st.save(u.o.StateDir); serr != nil {
			u.log.Error("update: clear the pending update", "err", serr)
		}
		return err
	}
	u.log.Info("update: installed; restarting into it", "from", u.o.Version, "to", to, "exe", u.o.Exe, "prev", prev)
	return nil
}
