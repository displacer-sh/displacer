package controller

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/compose"
)

// Every instance keeps an env file at <dir>/.displacer/env, so a dev server
// or test runner started in a worktree (or the main checkout) reaches that
// instance's services with no hand edits:
//
//	API_URL=http://api.feat-login.demo.localhost:7480   every service with an HTTP port
//	API_PORT_8080=41234                                 every host route (on 127.0.0.1), by container port
//	DATABASE_URL=…                                      lines from EnvContributors
//
// The controller rewrites it whenever forks or ports change, and removes it
// on down. Other parts of displacer add lines through EnvContributor.

// EnvVar is one line of an env file.
type EnvVar struct {
	Name  string
	Value string
}

// EnvContributor adds lines to an instance's env file. Env is called every
// time the file is rewritten, with no controller lock held; it may call the
// controller's exported methods (Identity, IsOverlay, Forked, Project…). A
// line whose name matches one displacer wrote replaces it. A contributor
// whose values change on their own calls RefreshEnv.
type EnvContributor interface {
	Env(ctx context.Context, c *Controller) ([]EnvVar, error)
}

// EnvContributorFunc adapts a function to EnvContributor.
type EnvContributorFunc func(ctx context.Context, c *Controller) ([]EnvVar, error)

// Env calls f.
func (f EnvContributorFunc) Env(ctx context.Context, c *Controller) ([]EnvVar, error) {
	return f(ctx, c)
}

// AddEnvContributor registers a contributor and rewrites the env file if
// the instance is up.
func (c *Controller) AddEnvContributor(ctx context.Context, ec EnvContributor) {
	c.envMu.Lock()
	c.env = append(c.env, ec)
	up := c.envUp
	c.envMu.Unlock()
	if up {
		c.RefreshEnv(ctx)
	}
}

// EnvFile is the path of the instance's env file.
func (c *Controller) EnvFile() string { return filepath.Join(c.dir(), "env") }

// EnvName turns a service name into an env variable prefix: uppercase, with
// anything but letters and digits replaced by an underscore.
func EnvName(s string) string {
	b := []byte(strings.ToUpper(s))
	for i, r := range b {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			b[i] = '_'
		}
	}
	return string(b)
}

// RefreshEnv rewrites the env file from the instance's current forks,
// ports and contributors. Failures are reported as events.
func (c *Controller) RefreshEnv(ctx context.Context) {
	c.envMu.Lock()
	defer c.envMu.Unlock()
	c.envUp = true
	vars := c.envVars(ctx)
	var b strings.Builder
	fmt.Fprintf(&b, "# Written by displacer for %s; rewritten when its services change.\n", c.id)
	b.WriteString("# Load it in a dev server or test runner, e.g. `set -a; . .displacer/env; set +a`.\n")
	for _, v := range vars {
		fmt.Fprintf(&b, "%s=%s\n", v.Name, v.Value)
	}
	if err := writeFileAtomic(c.EnvFile(), []byte(b.String())); err != nil {
		c.problem("env file %s: %v", c.EnvFile(), err)
	}
}

// removeEnv deletes the env file on down.
func (c *Controller) removeEnv() {
	c.envMu.Lock()
	defer c.envMu.Unlock()
	c.envUp = false
	if err := os.Remove(c.EnvFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		c.log.Warn("remove env file", "path", c.EnvFile(), "err", err)
	}
}

// envVars is the file's lines in order: URLs, ports, then contributions.
// c.envMu is held.
func (c *Controller) envVars(ctx context.Context) []EnvVar {
	var vars []EnvVar
	for _, svc := range c.proj.SortedNames() {
		if u := c.URL(svc); u != "" {
			vars = append(vars, EnvVar{EnvName(svc) + "_URL", u})
		}
	}
	c.mu.RLock()
	for _, svc := range c.proj.SortedNames() {
		for _, hp := range c.hostPortsOf(svc) {
			if hp.Replica > 1 { // a range's first port stands for the service
				continue
			}
			vars = append(vars, EnvVar{fmt.Sprintf("%s_PORT_%d", EnvName(svc), hp.Container), strconv.Itoa(hp.Host)})
		}
	}
	c.mu.RUnlock()
	index := map[string]int{}
	for i, v := range vars {
		index[v.Name] = i
	}
	for _, ec := range c.env {
		more, err := ec.Env(ctx, c)
		if err != nil {
			c.problem("env file: %v", err)
			continue
		}
		for _, v := range more {
			if i, ok := index[v.Name]; ok {
				vars[i] = v
				continue
			}
			index[v.Name] = len(vars)
			vars = append(vars, v)
		}
	}
	return vars
}

// hostPortsOf is where this machine reaches svc's ports: the compose ports
// for a base, an overlay's allocated ports for its forks, and the base's
// ports for an overlay's unforked services. c.mu is held.
func (c *Controller) hostPortsOf(svc string) []HostPort {
	var out []HostPort
	composePorts := func(s *compose.Service) {
		for _, pm := range s.Published {
			ip := pm.HostIP
			if ip == "" || ip == "0.0.0.0" {
				ip = "127.0.0.1"
			}
			out = append(out, HostPort{Container: pm.Container, IP: ip, Host: pm.Host, Replica: pm.Replica})
		}
	}
	switch {
	case !c.IsOverlay():
		composePorts(c.proj.Services[svc])
	case c.forks[svc]:
		for _, pm := range c.proj.Services[svc].Published {
			if hp := c.hostPorts[routeKey(svc, pm)]; hp != 0 {
				out = append(out, HostPort{Container: pm.Container, IP: "127.0.0.1", Host: hp, Replica: pm.Replica})
			}
		}
	case c.base.proj.Services[svc] != nil:
		composePorts(c.base.proj.Services[svc])
	}
	return out
}

// writeFileAtomic writes through a temporary file, so a reader never sees
// half a file.
func writeFileAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".env-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
