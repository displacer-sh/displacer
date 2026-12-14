package node

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"displacer.sh/displacer/internal/engine"
)

// PruneImages removes warmed images no container uses that are past the
// cache's budget, and forgets booked images that are gone. An image wanted
// again while pruning looked is kept.
func (r *Runtime) PruneImages(ctx context.Context) error {
	c := r.opts.Images
	if c.Book == "" || (c.MaxAge == 0 && c.MaxSize == 0) {
		return nil
	}
	inUse, err := r.Engine.ImagesInUse(ctx)
	if err != nil {
		return err
	}
	b := &r.warm
	b.mu.Lock()
	r.loadBook()
	refs := make([]string, 0, len(b.images))
	for ref := range b.images {
		refs = append(refs, ref)
	}
	b.mu.Unlock()

	var cands []cachedImage
	var gone []string
	for _, ref := range refs {
		info, err := r.Engine.Image(ctx, ref)
		if errors.Is(err, engine.ErrNotFound) {
			gone = append(gone, ref)
			continue
		} else if err != nil {
			return err
		}
		b.mu.Lock()
		used := b.images[ref].Used
		b.mu.Unlock()
		recent := time.Since(used) < pruneGrace
		cands = append(cands, cachedImage{Ref: ref, ID: info.ID, Size: info.Size, Used: used, InUse: inUse[info.ID] || recent})
	}
	var errs []error
	for _, ref := range pickPrune(cands, time.Now(), c.MaxAge, c.MaxSize) {
		removed, err := r.pruneImage(ctx, ref)
		if err != nil && !errors.Is(err, engine.ErrNotFound) {
			errs = append(errs, fmt.Errorf("remove %s: %w", ref, err))
			continue
		}
		if !removed {
			continue
		}
		r.opts.Log.Info("pruned warmed image", "image", ref)
		gone = append(gone, ref)
	}
	if len(gone) > 0 {
		b.mu.Lock()
		for _, ref := range gone {
			delete(b.images, ref)
		}
		r.saveBook()
		b.mu.Unlock()
	}
	return errors.Join(errs...)
}

// pruneImage removes one warmed image unless it was wanted since pruning
// looked (a service starting from it), with no service starting meanwhile.
func (r *Runtime) pruneImage(ctx context.Context, ref string) (bool, error) {
	b := &r.warm
	b.starting.Lock()
	defer b.starting.Unlock()
	b.mu.Lock()
	used := b.images[ref].Used
	b.mu.Unlock()
	if time.Since(used) < pruneGrace {
		return false, nil
	}
	return true, r.Engine.ImageRemove(ctx, ref)
}

// PruneImagesEvery prunes warmed images now and every interval until ctx
// ends; an image falls out of the age budget without anyone asking. An
// engine that keeps builds elsewhere (engine.BuildPruner) prunes them too.
func (r *Runtime) PruneImagesEvery(ctx context.Context, every time.Duration) {
	for {
		if err := r.PruneImages(ctx); err != nil && ctx.Err() == nil {
			r.opts.Log.Warn("pruning warmed images", "err", err)
		}
		if p, ok := r.Engine.(engine.BuildPruner); ok {
			if err := p.PruneBuilds(ctx, r.pushLogins(ctx)); err != nil && ctx.Err() == nil {
				r.opts.Log.Warn("pruning builds", "err", err)
			}
		}
		select {
		case <-time.After(every):
		case <-ctx.Done():
			return
		}
	}
}

// cachedImage is one warmed image as pruning sees it.
type cachedImage struct {
	Ref   string
	ID    string
	Size  int64
	Used  time.Time
	InUse bool // a container, anyone's, was created from it
}

// pickPrune chooses the warmed images to remove: those no container uses
// that weren't wanted for maxAge, then the least recently wanted while the
// rest take more than maxSize. Images sharing an ID count once, so an
// image's size is freed only when its last kept tag goes.
func pickPrune(imgs []cachedImage, now time.Time, maxAge time.Duration, maxSize int64) []string {
	var keep []cachedImage
	var out []string
	for _, im := range imgs {
		switch {
		case im.InUse:
		case maxAge > 0 && now.Sub(im.Used) > maxAge:
			out = append(out, im.Ref)
		default:
			keep = append(keep, im)
		}
	}
	if maxSize <= 0 {
		return out
	}
	sort.Slice(keep, func(i, j int) bool {
		if !keep[i].Used.Equal(keep[j].Used) {
			return keep[i].Used.Before(keep[j].Used)
		}
		return keep[i].Ref < keep[j].Ref
	})
	refs := map[string]int{}
	var total int64
	for _, im := range keep {
		if refs[im.ID]++; refs[im.ID] == 1 {
			total += im.Size
		}
	}
	for _, im := range keep {
		if total <= maxSize {
			break
		}
		out = append(out, im.Ref)
		if refs[im.ID]--; refs[im.ID] == 0 {
			total -= im.Size
		}
	}
	return out
}
