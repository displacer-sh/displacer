package controller

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/wire"
)

// Adopting what runs. Docker is the state: a daemon that starts again
// finds its services' containers still running, and keeps each one whose
// fingerprint label matches what it would start now. The fingerprint is
// the spec the container was created from and, for a built service, the
// content of its build context as the build would send it (.dockerignore
// applied, modification times left out). A changed spec or source starts
// that service again; everything else is left untouched. An agent older
// than ContainerState.Fingerprint reports none, and its services start
// again as they always did.
//
// Containers carry engine.LabelSchema, the version of the label set. One
// without it was made before it existed and is version 1: it is adopted as
// ever. One from a newer displacer than this build knows is left alone,
// neither adopted nor removed, and its slot is not started over it (foreign);
// status says so.

// runSpec is the spec svc runs with on node n. A team machine opens the
// environment's secrets for it, so only there does it name the team
// environment. This machine runs it with the compose environment alone.
func (c *Controller) runSpec(svc, n string) wire.ServiceSpec {
	spec := c.serviceSpec(svc)
	if n != c.localName() {
		spec.Environment = c.defaults.EnvironmentOf(svc)
		c.sourceSpec(&spec, svc)
	}
	return spec
}

// fingerprintOf is the fingerprint svc's container on n should carry: ""
// when its build context or a secret file can't be read, which never
// matches. The build context's path isn't an input, only its content, and
// a secret's contents are, hashed, so an edit to either starts it again.
func (c *Controller) fingerprintOf(svc string, spec wire.ServiceSpec) string {
	var src string
	s := c.proj.Services[svc]
	if err := ReadSecrets(s, &spec); err != nil {
		c.log.Debug("reading secrets", "service", svc, "err", err)
		return ""
	}
	if s.Build != nil {
		h, err := contextHash(s.Build.Context, s.Build.Dockerfile)
		if err != nil {
			c.log.Debug("hashing build context", "service", svc, "err", err)
			return ""
		}
		src = "dockerfile=" + s.Build.Dockerfile + "\x00" + h
		if len(s.Build.Args) > 0 || s.Build.Target != "" { // a build without them hashes as it did before
			b, _ := json.Marshal(struct {
				Args   map[string]string
				Target string
			}{s.Build.Args, s.Build.Target})
			src += "\x00" + string(b)
		}
	}
	return specFingerprint(spec, src)
}

// specFingerprint hashes a spec (without its own fingerprint) and its
// build context's hash, "" for a pulled image.
func specFingerprint(spec wire.ServiceSpec, src string) string {
	spec.Fingerprint = ""
	b, _ := json.Marshal(spec)
	h := sha256.New()
	h.Write(b)
	h.Write([]byte{0})
	h.Write([]byte(src))
	return "c1:" + hex.EncodeToString(h.Sum(nil))[:32]
}

// contextHash hashes the build context of dir as TarContext sends it:
// each entry's name, type, mode, link and content, not its times.
func contextHash(dir, dockerfile string) (string, error) {
	rc, err := TarContext(dir, dockerfile)
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	h := sha256.New()
	tr := tar.NewReader(rc)
	for {
		hd, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(h, "%s\x00%c\x00%o\x00%s\x00%d\x00", hd.Name, hd.Typeflag, hd.Mode, hd.Linkname, hd.Size)
		if _, err := io.Copy(h, tr); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// adoption sorts what node n reports for the instance against the plan:
// the slots whose service container is the one the plan wants (keep, by
// fingerprint, which want gives for a service), and the containers the
// plan has no place for (stale). A wanted container whose fingerprint
// differs is neither: starting the service replaces it. Shared servers
// and team bases are not the instance's and are never touched.
// A proxy in a planned slot isn't stale: it's replaced or removed as that
// slot is reconciled.
func adoption(n string, p plan, have []wire.ContainerState, want func(svc string) string) (keep []string, stale []wire.ContainerState) {
	for _, cs := range have {
		if cs.Shared != "" || cs.Service == "" || newerLabels(cs) {
			continue
		}
		sl := slot(n, cs.Service)
		w, planned := p.slots[sl]
		switch cs.Role {
		case "service":
			switch {
			case !planned || !w.real:
				stale = append(stale, cs)
			case (cs.State == "running" || cs.State == node.StateAsleep) &&
				cs.Fingerprint != "" && cs.Fingerprint == want(cs.Service):
				keep = append(keep, sl)
			}
		case "proxy":
			if !planned {
				stale = append(stale, cs)
			}
		}
	}
	return keep, stale
}

// newerLabels reports whether cs was made by a displacer whose label set is
// newer than this build knows. A container with no label set is version 1.
func newerLabels(cs wire.ContainerState) bool {
	return cs.LabelSchema > engine.SchemaVersion
}

// newerNote is what status says about a container newerLabels reports.
func newerNote(n string, cs wire.ContainerState) string {
	return fmt.Sprintf("%s on %s was made by a newer displacer (label format %d; this build knows %d). It is left alone: upgrade displacer to manage it",
		cs.Service, n, cs.LabelSchema, engine.SchemaVersion)
}

// adoptAtUp is adopt, once, in the reconcile up runs.
func (c *Controller) adoptAtUp(ctx context.Context, p plan) error {
	if c.adopting {
		c.adopting = false
		c.adopt(ctx, p)
	}
	return nil
}

// adopt keeps the instance's containers that already run as planned, on
// every node it may have them on (surveyAtUp asked each), and removes
// those the plan has no place for. Nodes that didn't answer are left for
// the reconcile that follows.
// Callers hold placeMu.
// A node with any of the instance's containers counts as used, so a node
// the plan no longer uses is torn down.
func (c *Controller) adopt(ctx context.Context, p plan) {
	survey := c.survey
	c.survey = nil
	for _, n := range sortedKeys(survey) {
		have := survey[n]
		fps := map[string]string{}
		want := func(svc string) string {
			if fp, ok := fps[svc]; ok {
				return fp
			}
			fps[svc] = c.fingerprintOf(svc, c.runSpec(svc, n))
			return fps[svc]
		}
		for _, cs := range have {
			if cs.Shared == "" && cs.Service != "" && newerLabels(cs) {
				c.mu.Lock()
				c.foreign[slot(n, cs.Service)] = true
				c.mu.Unlock()
				c.event("%s", newerNote(n, cs))
			}
		}
		keep, stale := adoption(n, p, have, want)
		for _, cs := range stale {
			ref := wire.Ref{Project: c.id, Service: cs.Service}
			rm := c.nodeFor(n).RemoveService
			if cs.Role == "proxy" {
				rm = c.nodeFor(n).RemoveProxy
			}
			if err := rm(ctx, ref); err != nil {
				c.log.Warn("adopt: remove", "node", n, "service", cs.Service, "role", cs.Role, "err", err)
			}
		}
		c.mu.Lock()
		if len(have) > 0 {
			c.used[n] = true
		}
		for _, sl := range keep {
			c.running[sl] = true
		}
		c.mu.Unlock()
		for _, sl := range keep {
			_, svc := splitSlot(sl)
			c.event("%s is already running on %s, unchanged", svc, n)
		}
	}
}
