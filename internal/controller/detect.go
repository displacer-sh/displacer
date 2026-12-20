package controller

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"displacer.sh/displacer/internal/changes"
)

// Change detection runs git, and status and advice are read every few
// seconds while the app is open, for every worktree at once. So status and
// advice reuse a report younger than detectReuse, and wait for one already
// being made; Sync and builds detect afresh, so what they act on is what is
// on disk. Detections take a slot from Deps.DetectSlots while git runs, so
// many worktrees read together don't start all their git commands at once.

// detectReuse is how old a change report status and advice may show.
const detectReuse = 30 * time.Second

// detectTimeout bounds one detection, waiting for a slot included.
const detectTimeout = 10 * time.Second

// detectCache is an overlay's last change report and its detector.
type detectCache struct {
	det changes.Detector

	mu   sync.Mutex
	rep  changes.Report
	err  error
	at   time.Time     // when the stored detection started; zero: none yet
	busy chan struct{} // closed when the detection in progress ends; nil when none
}

// detect works out the overlay's changes now and keeps the report for
// detectRecent.
func (c *Controller) detect(ctx context.Context) (changes.Report, error) {
	if !c.IsOverlay() {
		return changes.Report{}, errors.New("only a worktree overlay has changes")
	}
	ctx, cancel := context.WithTimeout(ctx, detectTimeout)
	defer cancel()
	dc := &c.changes
	at := time.Now()
	if err := c.takeDetectSlot(ctx); err != nil {
		return changes.Report{}, err
	}
	r, err := dc.det.Detect(ctx, c.proj, c.base.proj)
	c.giveDetectSlot()
	if ctx.Err() != nil {
		// git killed at the deadline says "signal: killed"; say why.
		return changes.Report{}, fmt.Errorf("%w: %v", ctx.Err(), err)
	}
	dc.mu.Lock()
	if at.After(dc.at) {
		dc.rep, dc.err, dc.at = r, err, at
	}
	dc.mu.Unlock()
	return r, err
}

// detectRecent is the overlay's last change report when it is younger
// than detectReuse, else a new one. Callers that come while one is being
// made wait for it. When a new one can't be made in time, the last report
// stands in for it.
func (c *Controller) detectRecent(ctx context.Context) (changes.Report, error) {
	if !c.IsOverlay() {
		return changes.Report{}, errors.New("only a worktree overlay has changes")
	}
	dc := &c.changes
	for {
		dc.mu.Lock()
		if !dc.at.IsZero() && time.Since(dc.at) < detectReuse {
			r, err := dc.rep, dc.err
			dc.mu.Unlock()
			return r, err
		}
		busy := dc.busy
		if busy == nil {
			dc.busy = make(chan struct{})
			dc.mu.Unlock()
			break
		}
		dc.mu.Unlock()
		select {
		case <-busy:
		case <-ctx.Done():
			return c.lastReport(ctx.Err())
		}
	}
	r, err := c.detect(ctx)
	dc.mu.Lock()
	close(dc.busy)
	dc.busy = nil
	dc.mu.Unlock()
	if err != nil && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
		return c.lastReport(err)
	}
	return r, err
}

// lastReport is the stored report, or err when there is none.
func (c *Controller) lastReport(err error) (changes.Report, error) {
	dc := &c.changes
	dc.mu.Lock()
	defer dc.mu.Unlock()
	if dc.at.IsZero() {
		return changes.Report{}, err
	}
	return dc.rep, dc.err
}

// takeDetectSlot waits for one of Deps.DetectSlots; with none, it returns
// at once.
func (c *Controller) takeDetectSlot(ctx context.Context) error {
	if c.detectSlots == nil {
		return nil
	}
	select {
	case c.detectSlots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// giveDetectSlot returns the slot takeDetectSlot took.
func (c *Controller) giveDetectSlot() {
	if c.detectSlots != nil {
		<-c.detectSlots
	}
}
