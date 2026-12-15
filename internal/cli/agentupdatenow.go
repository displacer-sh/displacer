package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"displacer.sh/displacer/internal/release"
	"displacer.sh/displacer/internal/selfupdate"
	"displacer.sh/displacer/internal/version"
	"displacer.sh/displacer/internal/wire"
)

// agentUpdates answers the updates people ask of this agent from their
// laptops (wire.MUpdate): its own channel and keys, checked now.
type agentUpdates struct {
	u       *selfupdate.Updater // nil when broken
	broken  error               // why a channel that is set can't work
	hold    string              // why something else updates this agent (holdReason); empty when it replaces itself
	restart func()
	log     *slog.Logger
}

// hooks are node.Options.Update and Release for this agent: nil for both
// with no channel, so the runtime says there's none. minBuild reads the
// team's minimum build at the time of each ask.
func (a *agentUpdates) hooks(minBuild func() string) (
	func(context.Context, wire.UpdateParams) (wire.UpdateResult, func(), error), func() *wire.ReleaseStatus) {
	if a == nil {
		return nil, nil
	}
	return func(ctx context.Context, p wire.UpdateParams) (wire.UpdateResult, func(), error) {
		return a.now(ctx, p, minBuild())
	}, a.status
}

// now runs the update p asks for. It never goes below minBuild, the team's
// minimum. After an install it leaves the restart to the func it returns,
// which runs once the reply is out.
func (a *agentUpdates) now(ctx context.Context, p wire.UpdateParams, minBuild string) (wire.UpdateResult, func(), error) {
	if a.u == nil {
		return wire.UpdateResult{}, nil, fmt.Errorf("this agent's release channel doesn't work: %w", a.broken)
	}
	a.log.Info("update: asked for", "version", p.Version, "allow_downgrade", p.AllowDowngrade, "check", p.Check, "min_build", minBuild)
	ask := release.Ask{Version: p.Version, AllowDowngrade: p.AllowDowngrade, MinBuild: minBuild}
	plan, err := a.u.Now(ctx, ask, p.Check || a.hold != "")
	res, err := updateResult(plan, err)
	switch {
	case err != nil:
		a.log.Warn("update: asked for, and failed", "err", err)
		return res, nil, err
	case res.Outcome == wire.UpdateAvailable && a.hold != "" && !p.Check:
		res.Outcome = wire.UpdateRefused
		res.Reason = "this agent doesn't replace itself: " + a.hold + " (to " + res.Offered + ")"
	case res.Outcome == wire.UpdateAvailable && !p.Check:
		res.Outcome = wire.UpdateInstalling
		to := res.Offered
		return res, func() {
			a.log.Info("update: exiting so the new build starts", "from", version.Version, "to", to)
			a.restart()
		}, nil
	}
	return res, nil, nil
}

// updateResult is what selfupdate.Updater.Now said, for the wire: nothing
// to do, a release to take, a refusal of a verified one, or an error.
func updateResult(p selfupdate.Plan, err error) (wire.UpdateResult, error) {
	res := wire.UpdateResult{From: version.Version, Offered: p.Manifest.Version}
	switch {
	case errors.Is(err, release.ErrUpToDate):
		res.Outcome = wire.UpdateCurrent
	case err != nil && p.Manifest.Version != "":
		res.Outcome, res.Reason = wire.UpdateRefused, err.Error()
	case err != nil:
		return wire.UpdateResult{}, err
	default:
		res.Outcome = wire.UpdateAvailable
	}
	return res, nil
}

// status is what the channel offered at the last check, for the agent's
// stats; nil before the first.
func (a *agentUpdates) status() *wire.ReleaseStatus {
	if a.u == nil {
		return &wire.ReleaseStatus{Error: a.broken.Error()}
	}
	s := a.u.Status()
	if s.Checked.IsZero() {
		return nil
	}
	return &wire.ReleaseStatus{Offered: s.Offered, Newer: s.Newer, Checked: s.Checked, Error: s.Error}
}
