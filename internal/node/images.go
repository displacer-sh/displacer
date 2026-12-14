package node

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/registry"
	"displacer.sh/displacer/internal/statefile"
	"displacer.sh/displacer/internal/wire"
)

// ImageCache is a runtime's budget for warmed images. The package doc's
// "Warming" section says what warming is for.
type ImageCache struct {
	// Book is the file that lists the images this node pulled for
	// warming. "" keeps no list, so nothing is ever pruned. A laptop keeps
	// every image, for working offline.
	Book string
	// MaxAge prunes a warmed image nobody asked for or ran for this long.
	// 0 means no limit.
	MaxAge time.Duration
	// MaxSize prunes the least recently used warmed images while those no
	// container uses take more than this many bytes. 0 means no limit.
	MaxSize int64
}

// warmEntry is one image in the book.
type warmEntry struct {
	Pulled time.Time `json:"pulled"`
	Used   time.Time `json:"used"` // last warmed, pulled or run
}

const (
	warmPulls       = 2                // warming pulls at once, across owners
	warmPullTimeout = 30 * time.Minute // a warming pull, including its wait
	// pruneGrace keeps an image wanted this recently: it was just warmed
	// for a move, or a service is about to start from it.
	pruneGrace = 10 * time.Minute
)

// warmBook is the images this node pulled for warming, by canonical
// reference (registry.CanonicalRef). Several owners share its pulls fairly:
// each owner warms one image at a time and at most warmPulls run at once,
// so one owner asking for a huge image delays others by one slot at most.
type warmBook struct {
	mu     sync.Mutex
	loaded bool
	images map[string]warmEntry

	slots  chan struct{}            // warmPulls, made on first use
	owners map[string]chan struct{} // one pull per owner
	// starting is held (read) from making sure of an image to creating a
	// container from it, and (write) by pruning while it removes one, so a
	// service never starts from an image pruned under it.
	starting sync.RWMutex
}

// pullSlot waits for owner's turn and a free slot, and returns the release.
func (b *warmBook) pullSlot(ctx context.Context, owner string) (func(), error) {
	b.mu.Lock()
	if b.slots == nil {
		b.slots, b.owners = make(chan struct{}, warmPulls), map[string]chan struct{}{}
	}
	mine := b.owners[owner]
	if mine == nil {
		mine = make(chan struct{}, 1)
		b.owners[owner] = mine
	}
	b.mu.Unlock()
	select {
	case mine <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting to pull: %w", ctx.Err())
	}
	select {
	case b.slots <- struct{}{}:
	case <-ctx.Done():
		<-mine
		return nil, fmt.Errorf("waiting to pull: %w", ctx.Err())
	}
	return func() { <-b.slots; <-mine }, nil
}

// WarmImage is WarmImageFor this node's own user (a laptop).
func (r *Runtime) WarmImage(ctx context.Context, ref string) (wire.ImageWarmed, error) {
	return r.WarmImageFor(ctx, "", ref)
}

// WarmImageFor pulls a registry image for owner if this node lacks it, and
// books it as warmed, so it may be pruned once unused. Warming one already
// here only notes it was wanted again.
func (r *Runtime) WarmImageFor(ctx context.Context, owner, ref string) (wire.ImageWarmed, error) {
	ctx, cancel := context.WithTimeout(ctx, warmPullTimeout)
	defer cancel()
	release, err := r.warm.pullSlot(ctx, owner)
	if err != nil {
		return wire.ImageWarmed{}, err
	}
	pulled, err := r.ensurePulled(ctx, ref)
	release()
	if err != nil {
		return wire.ImageWarmed{}, err
	}
	var out wire.ImageWarmed
	if pulled {
		out.Pulled = true
		if info, err := r.Engine.Image(ctx, ref); err == nil {
			out.Bytes = info.Size
		}
		r.opts.Log.Info("warmed image", "image", ref, "bytes", out.Bytes)
	}
	r.touchImage(ref, pulled)
	if pulled {
		if err := r.PruneImages(ctx); err != nil {
			r.opts.Log.Warn("pruning warmed images", "err", err)
		}
	}
	return out, nil
}

// EnsureImage pulls an image if this node doesn't have it, with the
// caller's login (pull.go).
func (r *Runtime) EnsureImage(ctx context.Context, image string) error {
	_, err := r.ensurePulled(ctx, image)
	if err == nil {
		r.touchImage(image, false)
	}
	return err
}

// touchImage notes ref was wanted now. A warming pull books it; anything
// else only refreshes an image already booked.
func (r *Runtime) touchImage(ref string, pulled bool) {
	if r.opts.Images.Book == "" {
		return
	}
	ref = registry.CanonicalRef(ref)
	b := &r.warm
	b.mu.Lock()
	defer b.mu.Unlock()
	r.loadBook()
	now := time.Now()
	e, ok := b.images[ref]
	switch {
	case pulled:
		e.Pulled = now
	case !ok:
		return
	}
	e.Used = now
	b.images[ref] = e
	r.saveBook()
}

// loadBook reads the book once. b.mu is held. Older books kept refs as
// they were asked for, so it canonicalizes them and keeps the most recent
// entry for each.
func (r *Runtime) loadBook() {
	b := &r.warm
	if b.loaded {
		return
	}
	b.loaded, b.images = true, map[string]warmEntry{}
	var f bookFile
	if _, err := bookFormat.Load(r.opts.Images.Book, &f); err != nil {
		r.opts.Log.Warn("reading warmed images", "err", err)
		return
	}
	for ref, e := range f.Images {
		ref = registry.CanonicalRef(ref)
		if old, ok := b.images[ref]; !ok || old.Used.Before(e.Used) {
			b.images[ref] = e
		}
	}
}

// bookFile is the warmed-images book. Format 1 was the bare map of image to
// entry; format 2 holds it under "images" so it can carry a version.
type bookFile struct {
	Images map[string]warmEntry `json:"images"`
}

// bookFormat versions the book file.
var bookFormat = statefile.Format{Current: 2, Steps: []statefile.Step{statefile.Wrap("images")}}

// saveBook writes the book. b.mu is held.
func (r *Runtime) saveBook() {
	path := r.opts.Images.Book
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err == nil {
		err = bookFormat.Save(path, bookFile{Images: r.warm.images}, 0o600)
	}
	if err != nil {
		r.opts.Log.Warn("saving warmed images", "path", path, "err", err)
	}
}

// HasImage reports whether this node has an image.
func (r *Runtime) HasImage(ctx context.Context, ref string) (bool, error) {
	_, err := r.Engine.Image(ctx, ref)
	if errors.Is(err, engine.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
