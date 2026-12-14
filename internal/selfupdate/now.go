package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"time"

	"displacer.sh/displacer/internal/release"
)

// ErrOnTrial refuses a check while an installed update hasn't confirmed
// itself yet (Startup): its old binary is still what a rollback needs.
var ErrOnTrial = errors.New("an update is still on trial")

// Status is what the channel offered at the agent's last check.
type Status struct {
	Offered string    // the channel's release; "" if the check failed
	Newer   bool      // the agent would take it on its own
	Checked time.Time // zero: never checked
	Error   string    // why the last check failed
}

// Status returns what the last check found, whether the timer or a person
// asked for it.
func (u *Updater) Status() Status {
	u.smu.Lock()
	defer u.smu.Unlock()
	return u.last
}

// note records s, stamped now, as the last check's Status.
func (u *Updater) note(s Status) {
	s.Checked = time.Now().UTC()
	u.smu.Lock()
	u.last = s
	u.smu.Unlock()
}

// Now is a check a person asked for: the channel's release, weighed
// against what they asked ([release.Choose]), then installed unless
// checkOnly. It waits for a check or install already running. An error
// wrapping release.ErrUpToDate means there's nothing to do. A Plan with a
// manifest and an error is a refusal of a verified release; an error with
// no manifest is a failure to check or install.
func (u *Updater) Now(ctx context.Context, ask release.Ask, checkOnly bool) (Plan, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	st, err := loadState(u.o.StateDir)
	if err != nil {
		return Plan{}, err
	}
	if st.Pending != nil {
		return Plan{Manifest: release.Manifest{Version: st.Pending.To}},
			fmt.Errorf("%w: %s confirms itself once it has run %s", ErrOnTrial, st.Pending.To, ConfirmAfter)
	}
	p, err := u.check(ctx, ask)
	if err != nil || checkOnly {
		return p, err
	}
	if err := u.Apply(ctx, p); err != nil {
		return Plan{}, fmt.Errorf("install %s: %w", p.Manifest.Version, err)
	}
	return p, nil
}
