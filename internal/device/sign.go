package device

import (
	"context"
	"errors"
	"fmt"
	"time"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/teamlog"
	"displacer.sh/displacer/internal/trust"
)

// signAppend signs body at l's head, checks that it applies, appends it
// through c and then to l.
func signAppend(ctx context.Context, c control.Client, l *teamlog.Log, team string, k trust.Key,
	kind string, body any, now time.Time) (trust.Record, error) {
	r, err := signNext(l, team, k, kind, body, now)
	if err != nil {
		return trust.Record{}, err
	}
	if _, err := c.Append(ctx, r); err != nil {
		return trust.Record{}, err
	}
	if _, err := l.Add([]trust.Record{r}); err != nil {
		return trust.Record{}, err
	}
	return r, nil
}

// signNext signs a record at l's head and checks it against a copy of the
// state, so a refusal is explained here rather than by the control plane.
func signNext(l *teamlog.Log, team string, k trust.Key, kind string, body any, now time.Time) (trust.Record, error) {
	st := l.State()
	_, prev := st.Head()
	r, err := trust.Sign(k, team, st.Next(), prev, kind, body, now)
	if err != nil {
		return trust.Record{}, err
	}
	if err := st.Apply(r); err != nil {
		return trust.Record{}, err
	}
	return r, nil
}

// catchUp takes in the control plane's records past this log's head.
func catchUp(ctx context.Context, c control.Client, l *teamlog.Log) error {
	for {
		head, _ := l.Head()
		recs, err := c.Sync(ctx, l.Team(), head)
		if err != nil {
			return fmt.Errorf("sync the team's log: %w", err)
		}
		if len(recs) == 0 {
			return nil
		}
		added, err := l.Add(recs)
		if err != nil {
			return fmt.Errorf("sync the team's log: %w", err)
		}
		if len(added) == 0 {
			return nil
		}
	}
}

// sendFunc gets a signed record to the control plane: Append, or Approve
// for an enrollment.
type sendFunc func(ctx context.Context, c control.Client, r trust.Record) error

// appendSend is the sendFunc for an ordinary record: Append.
func appendSend(ctx context.Context, c control.Client, r trust.Record) error {
	_, err := c.Append(ctx, r)
	return err
}

// record signs body as kind with k and gets it into the team's log: it
// catches up with the control plane first, and once more if the control
// plane refuses (someone else appended meanwhile).
func (d *Device) record(ctx context.Context, k trust.Key, kind string, body any, send sendFunc) (trust.Record, error) {
	d.signMu.Lock()
	defer d.signMu.Unlock()
	l, err := d.teamLog()
	if err != nil {
		return trust.Record{}, err
	}
	c, err := d.caller(ctx)
	if err != nil {
		return trust.Record{}, err
	}
	return recordWith(ctx, c, l, k, kind, body, send, d.o.Now)
}

// recordWith is record through c, with d.signMu held.
func recordWith(ctx context.Context, c control.Client, l *teamlog.Log, k trust.Key, kind string, body any,
	send sendFunc, now func() time.Time) (trust.Record, error) {
	for try := 0; ; try++ {
		if err := catchUp(ctx, c, l); err != nil {
			return trust.Record{}, err
		}
		before, _ := l.Head()
		r, err := signNext(l, l.Team(), k, kind, body, now())
		if err != nil {
			return trust.Record{}, err
		}
		err = send(ctx, c, r)
		if err == nil {
			if _, err := l.Add([]trust.Record{r}); err != nil {
				return trust.Record{}, err
			}
			return r, nil
		}
		if try > 0 {
			return trust.Record{}, err
		}
		if cerr := catchUp(ctx, c, l); cerr != nil {
			return trust.Record{}, err
		}
		if after, _ := l.Head(); after == before {
			return trust.Record{}, err
		}
	}
}

// ErrNotAdmin is returned by anything that needs an admin key when this
// device's key isn't one of its team's.
var ErrNotAdmin = errors.New("this device isn't an admin of the team")

// adminKey is the device key, if it is one of the team's admin keys.
func (d *Device) adminKey() (trust.Key, error) {
	l, err := d.teamLog()
	if err != nil {
		return trust.Key{}, err
	}
	d.mu.Lock()
	k := d.key
	d.mu.Unlock()
	admin := false
	l.View(func(st *trust.State) { admin = st.IsAdminKey(k.ID()) })
	if !admin {
		return trust.Key{}, ErrNotAdmin
	}
	return k, nil
}

// rootKey is the team's root key, if this device holds it (its owner). A
// root.key that isn't the root the log names doesn't count.
func (d *Device) rootKey() (trust.Key, bool) {
	l, err := d.teamLog()
	if err != nil {
		return trust.Key{}, false
	}
	k, err := loadKeyIfExists(d.path(rootKeyFile))
	if err != nil || !k.Valid() {
		return trust.Key{}, false
	}
	ok := false
	l.View(func(st *trust.State) { ok = st.Root().ID() == k.ID() })
	return k, ok
}

// adminRecord appends a record signed with the admin key.
func (d *Device) adminRecord(ctx context.Context, kind string, body any) (trust.Record, error) {
	k, err := d.adminKey()
	if err != nil {
		return trust.Record{}, err
	}
	return d.record(ctx, k, kind, body, appendSend)
}
