package controller

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"displacer.sh/displacer/internal/compose"
)

// Warming. Pulling an image while a service moves makes the move as slow
// as the registry; pulling it before makes the move as fast as starting a
// container. While an instance is up the daemon asks every agent it could
// move to to pull its registry images in the background (WarmOn): the
// images of pulled services and the base images (FROM) of built ones.
// Images built here never go to an agent ahead of time: twenty laptops
// pushing every rebuild would swamp a shared server, so a build moves only
// when someone places its service there, as before.
//
// This machine keeps every service's image too, even of services running
// elsewhere (KeepHere), so `displacer offline` can start them with no
// network.

// RegistryImages is every registry image the instance's services use:
// pulled services' images and built services' base images, sorted.
func (c *Controller) RegistryImages() []string {
	set := map[string]bool{}
	for _, svc := range c.proj.SortedNames() {
		for _, im := range c.registryImagesOf(c.proj.Services[svc]) {
			set[im] = true
		}
	}
	return sortedKeys(set)
}

// registryImagesOf is what s pulls from a registry: its image, or its
// Dockerfile's base images. A Dockerfile that can't be read has none.
func (c *Controller) registryImagesOf(s *compose.Service) []string {
	if s.Build == nil {
		if s.Image == "" {
			return nil
		}
		return []string{s.Image}
	}
	return c.baseImagesOf(s)
}

// baseImagesOf is a built service's Dockerfile base images; none for a
// pulled service or a Dockerfile that can't be read.
func (c *Controller) baseImagesOf(s *compose.Service) []string {
	if s.Build == nil {
		return nil
	}
	df := s.Build.Dockerfile
	if df == "" {
		df = "Dockerfile"
	}
	if !filepath.IsAbs(df) {
		df = filepath.Join(s.Build.Context, df)
	}
	b, err := os.ReadFile(df)
	if err != nil {
		c.log.Debug("reading Dockerfile for its base images", "service", s.Name, "err", err)
		return nil
	}
	return BaseImages(string(b))
}

// WarmOn pulls the instance's registry images on node n that it lacks,
// one at a time. It stops at the first failure: an agent that predates
// warming answers ErrUnsupported to the first image.
func (c *Controller) WarmOn(ctx context.Context, n string) error {
	nd := c.nodeFor(n)
	for _, im := range c.RegistryImages() {
		t0 := time.Now()
		w, err := nd.WarmImage(ctx, im)
		if err != nil {
			return fmt.Errorf("warming %s on %s: %w", im, n, err)
		}
		if w.Pulled {
			c.event("warmed %s on %s (%s, %s)", im, n, HumanBytes(w.Bytes), time.Since(t0).Round(time.Second))
		}
	}
	return nil
}

// imageChecker is a node that can say whether it has an image: this
// machine's.
type imageChecker interface {
	HasImage(ctx context.Context, image string) (bool, error)
}

// KeepHere makes sure this machine has every image the instance's services
// run, for working offline: registry images are pulled, and a built service
// running elsewhere whose image isn't here is built here. Builds here use
// only this machine; nothing is pushed anywhere.
// A missing image that isn't built was pulled above, or couldn't be.
func (c *Controller) KeepHere(ctx context.Context) error {
	local := c.nodes.Local()
	var errs []error
	for _, im := range c.RegistryImages() {
		w, err := local.WarmImage(ctx, im)
		if err != nil {
			errs = append(errs, fmt.Errorf("pulling %s here: %w", im, err))
		} else if w.Pulled {
			c.event("pulled %s here, for working offline", im)
		}
	}
	for _, svc := range c.missingHere(ctx) {
		s := c.proj.Services[svc]
		if s.Build == nil {
			continue
		}
		if err := c.build(ctx, local, s, c.imageTag(s)); err != nil {
			errs = append(errs, fmt.Errorf("building %s here: %w", svc, err))
			continue
		}
		c.event("built %s here too, for working offline", svc)
	}
	return errors.Join(errs...)
}

// missingHere lists the services this instance runs on another node whose
// image this machine lacks: `displacer offline` would need the network
// for them.
func (c *Controller) missingHere(ctx context.Context) []string {
	hc, ok := c.nodes.Local().(imageChecker)
	if !ok {
		return nil
	}
	here := c.localName()
	var out []string
	for _, svc := range c.proj.SortedNames() {
		if !c.forked(svc) || c.placementOf(svc) == here {
			continue
		}
		if has, err := hc.HasImage(ctx, c.imageTag(c.proj.Services[svc])); err == nil && !has {
			out = append(out, svc)
		}
	}
	sort.Strings(out)
	return out
}

// readyImages gets the registry images svc needs onto node n before it
// moves there, saying whether they were warmed already. It reports
// whether every one is there now; an agent that predates warming pulls
// them when the service starts, as before.
func (c *Controller) readyImages(ctx context.Context, svc, n string) bool {
	nd := c.nodeFor(n)
	ok := true
	for _, im := range c.registryImagesOf(c.proj.Services[svc]) {
		t0 := time.Now()
		w, err := nd.WarmImage(ctx, im)
		switch {
		case errors.Is(err, ErrUnsupported):
			return false
		case err != nil:
			c.problem("%s: pulling %s on %s: %v", svc, im, n, err)
			ok = false
		case w.Pulled:
			c.event("%s: pulled %s on %s (%s); it wasn't warmed yet", svc, im, n, time.Since(t0).Round(time.Millisecond))
		default:
			c.event("%s: %s is already on %s: no pull", svc, im, n)
		}
	}
	return ok
}
