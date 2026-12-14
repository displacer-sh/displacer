package selfupdate

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"time"

	"displacer.sh/displacer/internal/version"
)

// ConfirmAfter is how long a new binary must run before its update counts
// as healthy and the old binary is deleted.
const ConfirmAfter = time.Minute

// MaxAttempts is how many times a new binary may start without staying up
// for ConfirmAfter. The next start rolls back to the old one.
const MaxAttempts = 3

// ErrRolledBack means Startup put the old binary back: the process must
// exit now so its supervisor starts that one.
var ErrRolledBack = errors.New("rolled back the update")

// Trial is a new binary on trial; Confirm ends it.
type Trial struct {
	dir string
	p   Pending
	log *slog.Logger
}

// Startup is the first thing an agent does. With no update pending it does
// nothing. When this binary is a pending update it counts the start, and
// past MaxAttempts it rolls back, marks the version bad and returns
// ErrRolledBack. Otherwise it returns the Trial to Confirm once the agent
// has run ConfirmAfter.
//
// A binary that isn't the pending version means the swap never took or
// someone installed a build by hand, so the pending update is dropped. If
// the rollback itself fails there's nothing to go back to, so the version
// is still marked bad and the agent keeps running this build rather than
// none.
func Startup(dir, self string, log *slog.Logger) (*Trial, error) {
	st, err := loadState(dir)
	if err != nil || st.Pending == nil {
		return nil, err
	}
	p := *st.Pending
	if version.Compare(self, p.To) != 0 {
		if version.Compare(self, p.From) == 0 {
			log.Warn("update: still running the old build; the update didn't take", "version", self, "wanted", p.To)
		} else {
			log.Info("update: running a build installed another way; dropping the pending update", "version", self, "pending", p.To)
		}
		removePrev(p, log)
		st.Pending = nil
		return nil, st.save(dir)
	}
	p.Attempts++
	if p.Attempts <= MaxAttempts {
		st.Pending = &p
		log.Info("update: on trial", "from", p.From, "to", p.To, "start", p.Attempts, "of", MaxAttempts, "confirm_after", ConfirmAfter)
		return &Trial{dir: dir, p: p, log: log}, st.save(dir)
	}
	log.Error("update: the new build never stayed up; rolling back", "from", p.To, "to", p.From, "starts", p.Attempts-1)
	if err := rollback(p); err != nil {
		st.Pending = nil
		st.Bad = append(st.Bad, p.To)
		return nil, errors.Join(err, st.save(dir))
	}
	st.Pending = nil
	st.Bad = append(st.Bad, p.To)
	if err := st.save(dir); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%w from %s to %s; it won't be installed again", ErrRolledBack, p.To, p.From)
}

// Confirm marks the update healthy: the old binary goes and the update is
// no longer pending. A nil Trial confirms nothing.
func (t *Trial) Confirm() error {
	if t == nil {
		return nil
	}
	st, err := loadState(t.dir)
	if err != nil {
		return err
	}
	if st.Pending == nil || st.Pending.To != t.p.To {
		return nil
	}
	removePrev(*st.Pending, t.log)
	st.Pending = nil
	if err := st.save(t.dir); err != nil {
		return err
	}
	t.log.Info("update: confirmed healthy", "version", t.p.To, "from", t.p.From)
	return nil
}

// removePrev deletes the old binary an update kept for a rollback.
func removePrev(p Pending, log *slog.Logger) {
	if p.Prev == "" {
		return
	}
	if err := os.Remove(p.Prev); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Warn("update: remove the old binary", "path", p.Prev, "err", err)
	}
}
