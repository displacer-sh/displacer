package daemon

import (
	"context"
	"net/http"
	"sync"
	"time"

	"aead.dev/minisign"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/release"
	"displacer.sh/displacer/internal/selfupdate"
	"displacer.sh/displacer/internal/version"
)

// The app asks the daemon whether there's a newer release for it. The
// daemon reads the release channel (DISPLACER_UPDATE_URL, the one agents
// update from, or the public releases for a release build: appChannel), checks its signature, and judges what the app's version
// should be told (release.Suggest): a new minor or major is suggested with
// its notes, a patch is only marked. The app installs with Sparkle from the
// manifest's appcast when a person asks.

// AppUpdate is /app/v1/update's answer.
type AppUpdate struct {
	release.Offer `tstype:",extends"`
	// Channel is false when no release channel is set: nothing is checked.
	Channel bool `json:"channel"`
	// Appcast is the Sparkle feed to install from, absolute.
	Appcast string    `json:"appcast,omitempty"`
	Checked time.Time `json:"checked,omitzero"` // when the channel was last read
	Error   string    `json:"error,omitempty"`  // why the last read failed
}

// appUpdates reads the channel at most once per its interval, unless a
// person asks for a check, and keeps the last manifest it verified.
type appUpdates struct {
	url    string
	keys   []minisign.PublicKey
	every  time.Duration
	client *http.Client

	mu      sync.Mutex
	m       release.Manifest
	have    bool
	checked time.Time
	err     error
}

// appChannel is the channel the app's updates come from: DISPLACER_UPDATE_URL
// when it's set, else the public releases for a release build. A dev build
// with none set checks nothing, so a build made by hand is never replaced by
// a release.
func appChannel(c config.Update, build string) string {
	if c.URL != "" || !version.IsRelease(build) {
		return c.URL
	}
	return release.PublicChannel
}

// retryAfterFailure is how soon a failed read of the channel is tried
// again, so a laptop that was offline hears of a release once it's back.
const retryAfterFailure = 10 * time.Minute

// newAppUpdates returns nil when there's no channel (appChannel) or this
// build trusts no release key, so the app is never offered anything it
// couldn't verify.
func newAppUpdates(c config.Update, build string) *appUpdates {
	c.URL = appChannel(c, build)
	if c.URL == "" {
		return nil
	}
	keys, err := release.TrustedKeys(c.Keys)
	if err != nil || len(keys) == 0 {
		return nil
	}
	return &appUpdates{url: c.URL, keys: keys, every: c.Every, client: &http.Client{Timeout: 20 * time.Second}}
}

// offer is what the channel means to an app at app. It reads the channel
// when its last read is older than the interval, or when check is set.
func (u *appUpdates) offer(ctx context.Context, app string, check bool) AppUpdate {
	if u == nil {
		return AppUpdate{Offer: release.Offer{Current: app}}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	stale := u.every
	if u.err != nil {
		stale = min(stale, retryAfterFailure)
	}
	if check || u.checked.IsZero() || time.Since(u.checked) >= stale {
		m, err := selfupdate.Fetch(ctx, u.client, u.url, u.keys)
		u.checked, u.err = time.Now(), err
		if err == nil {
			u.m, u.have = m, true
		}
	}
	out := AppUpdate{Offer: release.Offer{Current: app}, Channel: true, Checked: u.checked}
	if u.err != nil {
		out.Error = u.err.Error()
	}
	if !u.have {
		return out
	}
	out.Offer = release.Suggest(app, u.m)
	if u.m.Appcast != "" && out.Kind != release.OfferNone {
		if a, err := selfupdate.Resolve(u.url, u.m.Appcast); err == nil {
			out.Appcast = a
		}
	}
	return out
}

// AppUpdate is what the release channel offers the app at version app.
func (d *Daemon) AppUpdate(ctx context.Context, app string, check bool) AppUpdate {
	return d.updates.offer(ctx, app, check)
}
