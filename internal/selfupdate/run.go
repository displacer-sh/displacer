package selfupdate

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"displacer.sh/displacer/internal/release"
)

// firstCheck is how long after starting the agent first checks: after a
// new binary has had its ConfirmAfter.
const firstCheck = ConfirmAfter + time.Minute

// Run checks the channel after firstCheck, then every `every` give or take
// a tenth, and whenever now fires, until ctx ends. With install false it
// only reports what it would install (an agent whose image is the unit).
// After installing it calls restart with the new version and returns.
func (u *Updater) Run(ctx context.Context, every time.Duration, now <-chan struct{}, install bool, restart func(to string)) {
	t := time.NewTimer(firstCheck)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-now:
			u.log.Info("update: check asked for")
		}
		if to, ok := u.Once(ctx, install); ok {
			restart(to)
			return
		}
		t.Reset(jitter(every))
	}
}

// Once is one check, and an install when install is true and there's
// something to install. It returns the version installed.
func (u *Updater) Once(ctx context.Context, install bool) (string, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if st, err := loadState(u.o.StateDir); err == nil && st.Pending != nil {
		u.log.Info("update: skipping the check; an update is still on trial", "version", st.Pending.To)
		return "", false
	}
	p, err := u.Check(ctx)
	switch {
	case errors.Is(err, release.ErrUpToDate):
		u.log.Info("update: up to date", "version", u.o.Version)
	case err != nil:
		u.log.Warn("update: not updating", "err", err)
	case !install:
		u.log.Info("update: a newer release is available; this agent doesn't replace itself (update its image)",
			"version", u.o.Version, "available", p.Manifest.Version)
	default:
		if err := u.Apply(ctx, p); err != nil {
			u.log.Error("update: install failed; staying on this build", "version", u.o.Version, "wanted", p.Manifest.Version, "err", err)
			return "", false
		}
		return p.Manifest.Version, true
	}
	return "", false
}

// jitter is d give or take a tenth, so agents on one channel don't all
// check at once.
func jitter(d time.Duration) time.Duration {
	if d <= 0 {
		return time.Hour
	}
	tenth := int64(d / 10)
	if tenth == 0 {
		return d
	}
	return d - time.Duration(tenth) + time.Duration(rand.Int64N(2*tenth+1))
}
