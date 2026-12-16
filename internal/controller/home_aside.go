package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// keepAside, as svc goes back to the server it came home from, keeps the
// older copies of its volumes it left there under dated names, so this
// machine's data can take their place and nothing is lost. Callers hold
// placeMu.
func (c *Controller) keepAside(ctx context.Context, svc, to string) ([]string, error) {
	c.mu.RLock()
	a, ok := c.away[svc]
	c.mu.RUnlock()
	if !ok || a.From != to || len(a.Left) == 0 {
		return nil, nil
	}
	var notes []string
	stamp := a.Since.Format("20060102-1504")
	for _, v := range a.Left {
		kept := v + "_before_" + stamp
		if err := c.nodeFor(to).RenameVolume(ctx, wire.VolumeRename{Project: c.id, Volume: v, To: kept}); err != nil {
			return notes, fmt.Errorf("keep %s's older copy of %s: %w", to, v, err)
		}
		notes = append(notes, fmt.Sprintf("%s: %s's older copy of %s is kept as %s", svc, to, v, kept))
	}
	c.mu.Lock()
	a.Left = nil
	c.away[svc] = a
	c.mu.Unlock()
	return notes, c.saveState()
}

// takenError is a move refused because the target already has data in
// some of the volumes.
type takenError struct {
	volumes []string
	msg     string
}

func (e *takenError) Error() string { return e.msg }

// IsTaken says err is a move refused because the target has data of its
// own in the service's volumes: PlaceOptions.KeepAside moves anyway,
// keeping that data under a dated name.
func IsTaken(err error) bool {
	var te *takenError
	return errors.As(err, &te)
}

// keepTaken keeps the target's own data in volumes under dated names, so
// a move can copy over them. Callers hold placeMu.
func (c *Controller) keepTaken(ctx context.Context, svc, to string, volumes []string) ([]string, error) {
	stamp := time.Now().Format("20060102-1504")
	var notes []string
	for _, v := range volumes {
		kept := v + "_before_" + stamp
		if err := c.nodeFor(to).RenameVolume(ctx, wire.VolumeRename{Project: c.id, Volume: v, To: kept}); err != nil {
			return notes, fmt.Errorf("keep %s's own copy of %s: %w", to, v, err)
		}
		notes = append(notes, fmt.Sprintf("%s: %s's own copy of %s is kept as %s", svc, to, v, kept))
	}
	return notes, nil
}
