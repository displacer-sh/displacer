package device

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"displacer.sh/displacer/internal/teamlog"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// How often a waiting join asks after its request, at first and at most
// while the control plane can't be reached.
const (
	joinPoll    = 2 * time.Second
	joinPollMax = 30 * time.Second
)

// JoinRequest is a request to join a team, waiting for an admin. It's
// kept in join.json until it's approved, refused or cancelled, so a
// restart keeps waiting.
type JoinRequest struct {
	// Team is the ID of the team being joined.
	Team string `json:"team"`
	// ID is the control plane's ID for the enrollment request.
	ID int64 `json:"id"`
	// Words are the six words the person reads to their admin, who
	// compares them with the ones the control plane shows for the request.
	Words []string `json:"words"`
	// Control is the control plane the request was made with.
	Control ControlRef `json:"control"`
	// Left is the name of the untouched team of one StartJoin left first,
	// if any. It isn't saved in join.json.
	Left string `json:"left,omitempty"`
}

// joining is the join in progress; done is closed with its outcome.
type joining struct {
	req  JoinRequest
	done chan struct{}
	tf   TeamFile
	err  error
}

// errJoinCancelled is a join's outcome when Leave cancelled it.
var errJoinCancelled = errors.New("the join was cancelled")

// SplitCode splits an invite's code, TEAM:CODE (or TEAM.CODE), into the
// team ID and the one-time code. It checks only the shape: whether the
// code is good is for the control plane to say.
func SplitCode(code string) (team, oneTime string, err error) {
	code = strings.TrimSpace(code)
	team, oneTime, ok := strings.Cut(code, ":")
	if !ok {
		team, oneTime, ok = strings.Cut(code, ".")
	}
	if !ok || !trust.ValidID(team) || oneTime == "" {
		return "", "", errors.New("that isn't an invite code (it looks like TEAM:CODE)")
	}
	return team, oneTime, nil
}

// StartJoin asks the control plane at ref to let this device into the
// team the code is for, and waits in the background for an admin to
// approve it ([Device.WaitJoin]). A device in an untouched team of one
// leaves that team first. One in any other team gets [ErrInTeam]. When it
// left a team, the request it returns names it in Left, even on error.
func (d *Device) StartJoin(ctx context.Context, code string, ref ControlRef) (JoinRequest, error) {
	team, oneTime, err := SplitCode(code)
	if err != nil {
		return JoinRequest{}, err
	}
	if d.InTeam() && !d.Untouched() {
		return JoinRequest{}, ErrInTeam
	}
	c, err := d.callerFor(ctx, ref, nil)
	if err != nil {
		return JoinRequest{}, err
	}
	left := ""
	if d.InTeam() {
		st, _ := d.State()
		left = st.TeamName()
		if err := d.Leave(); err != nil {
			return JoinRequest{}, err
		}
		d.o.Log.Info("left the untouched team of one to join another", "team", left)
	}
	d.mu.Lock()
	pub := d.key.Public()
	d.mu.Unlock()
	res, err := c.Enroll(ctx, wire.CtlEnrollParams{Team: team, Code: oneTime, Kind: wire.CtlKindDevice, Key: pub, Name: d.o.Name})
	if err != nil {
		return JoinRequest{Left: left}, err
	}
	req := JoinRequest{Team: team, ID: res.ID, Words: res.Words, Control: ref}
	if err := writeJSON(d.path(joinFile), req); err != nil {
		return JoinRequest{Left: left}, err
	}
	d.beginJoin(req)
	req.Left = left
	return req, nil
}

// beginJoin makes req the join in progress and waits for it.
// A device that is closing keeps req in join.json for its next Open.
func (d *Device) beginJoin(req JoinRequest) {
	j := &joining{req: req, done: make(chan struct{})}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.joining, d.joined = j, nil
	if !d.goTrackedLocked(func() { d.runJoin(j) }) {
		j.err = errClosed
		close(j.done)
	}
}

// WaitJoin waits for the pending join's outcome: the team it joined, or
// why not. It returns early with ctx's error, leaving the join pending. A
// join that already ended, as one approved before anyone waited does,
// gives its outcome at once.
func (d *Device) WaitJoin(ctx context.Context) (TeamFile, error) {
	d.mu.Lock()
	j := d.joining
	if j == nil {
		j = d.joined
	}
	d.mu.Unlock()
	if j == nil {
		return TeamFile{}, errors.New("no join is waiting; `displacer join CODE --control ADDR` starts one")
	}
	select {
	case <-j.done:
		return j.tf, j.err
	case <-ctx.Done():
		return TeamFile{}, ctx.Err()
	}
}

// PendingJoin returns the join waiting for approval, and false if there's
// none.
func (d *Device) PendingJoin() (JoinRequest, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.joining == nil {
		return JoinRequest{}, false
	}
	return d.joining.req, true
}

// Joining returns the control plane of a join waiting for approval, and
// false if there's none. The daemon keeps its link to that control plane
// up until the join finishes.
func (d *Device) Joining() (ControlRef, bool) {
	req, ok := d.PendingJoin()
	return req.Control, ok
}

// runJoin asks after j's request until it is approved (then finishes the
// join), refused, expired or cancelled. While the control plane can't be
// reached it keeps trying, backing off up to joinPollMax. Stopping the
// device leaves the join pending. The control plane's "no such enrollment
// request" is recognized by its text.
func (d *Device) runJoin(j *joining) {
	defer close(j.done)
	wait := joinPoll
	for {
		if !d.isJoining(j) {
			j.err = errJoinCancelled
			return
		}
		status, err := d.joinStatus(j)
		switch {
		case err != nil && strings.Contains(err.Error(), "no such enrollment request"):
			d.endJoin(j)
			j.err = errors.New("the control plane has no such request; ask your admin for a new invite")
			return
		case err != nil:
			d.o.Log.Info("join: ask after the request", "err", err)
			wait = min(wait*2, joinPollMax)
		case status == wire.CtlApproved:
			j.tf, j.err = d.finishJoin(d.ctx, j)
			if j.err == nil || !errors.Is(j.err, errSyncJoin) {
				return
			}
			d.o.Log.Info("join", "err", j.err)
			wait = min(wait*2, joinPollMax)
		case status == wire.CtlRefused || status == wire.CtlExpired:
			d.endJoin(j)
			j.err = fmt.Errorf("your request to join was %s", status)
			return
		default:
			wait = joinPoll
		}
		select {
		case <-time.After(wait):
		case <-d.ctx.Done():
			j.err = d.ctx.Err()
			return
		}
	}
}

// joinStatus asks the control plane how j's request stands.
func (d *Device) joinStatus(j *joining) (string, error) {
	ctx, cancel := context.WithTimeout(d.ctx, 30*time.Second)
	defer cancel()
	c, err := d.callerFor(ctx, j.req.Control, nil)
	if err != nil {
		return "", err
	}
	return c.EnrollStatus(ctx, j.req.ID)
}

// isJoining reports whether j is still the join in progress.
func (d *Device) isJoining(j *joining) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.joining == j
}

// endJoin forgets j, if it is still the join in progress.
func (d *Device) endJoin(j *joining) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.joining == j {
		d.joining, d.joined = nil, j
		_ = os.Remove(d.path(joinFile))
	}
}

// errSyncJoin wraps a failure to fetch an approved join's log, which is
// tried again.
var errSyncJoin = errors.New("sync the team's log")

// finishJoin fetches the log of an approved join, checks it verifies and
// names this device's key and TLS certificate, and makes it this device's
// team. A log that fails those checks ends the join. Failing to reach the
// control plane wraps errSyncJoin, and runJoin tries again.
func (d *Device) finishJoin(ctx context.Context, j *joining) (TeamFile, error) {
	d.joinMu.Lock()
	defer d.joinMu.Unlock()
	if !d.isJoining(j) {
		return TeamFile{}, errJoinCancelled
	}
	c, err := d.callerFor(ctx, j.req.Control, nil)
	if err != nil {
		return TeamFile{}, fmt.Errorf("%w: %w", errSyncJoin, err)
	}
	_ = os.Remove(d.path(logFile))
	l, err := teamlog.Open(d.path(logFile))
	if err != nil {
		return TeamFile{}, err
	}
	for {
		head, _ := l.Head()
		recs, err := c.Sync(ctx, j.req.Team, head)
		if err != nil {
			return TeamFile{}, fmt.Errorf("%w: %w", errSyncJoin, err)
		}
		if len(recs) == 0 {
			break
		}
		if _, err := l.Add(recs); err != nil {
			_ = os.Remove(d.path(logFile))
			d.endJoin(j)
			return TeamFile{}, fmt.Errorf("the team's log doesn't verify: %w", err)
		}
	}
	dev, ok := d.enrolledIn(l)
	if !ok || l.Team() != j.req.Team {
		_ = os.Remove(d.path(logFile))
		d.endJoin(j)
		return TeamFile{}, errors.New("the team's log doesn't enroll this device's key and certificate")
	}
	t := TeamFile{Team: j.req.Team, Person: dev.Person, Device: dev.ID, Control: j.req.Control}
	if err := d.setTeam(t, l, nil); err != nil {
		return TeamFile{}, err
	}
	d.endJoin(j)
	d.o.Log.Info("joined team", "team", t.Team, "control", j.req.Control.String())
	d.renewSoon()
	return t, nil
}

// enrolledIn finds this device's record in l: its key and TLS certificate.
func (d *Device) enrolledIn(l *teamlog.Log) (trust.Device, bool) {
	d.mu.Lock()
	pub := d.key.Public()
	d.mu.Unlock()
	var dev trust.Device
	var ok bool
	l.View(func(st *trust.State) {
		dev, ok = st.DeviceByTLS(d.TLS())
		ok = ok && dev.Key.Equal(pub)
	})
	return dev, ok
}
