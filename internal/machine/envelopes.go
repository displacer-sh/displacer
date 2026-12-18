package machine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/sealed"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// envPush is ctl.env.push: an environment's envelope, kept only if the
// team's current env.set record names it and this machine.
func (m *Machine) envPush(_ context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	var in wire.CtlEnvelope
	if err := strictJSON(params, &in); err != nil {
		return nil, fmt.Errorf("bad envelope: %w", err)
	}
	if err := m.takeEnvelope(in); err != nil {
		m.o.Log.Info("envelope refused", "from", p.Name, "env", in.Env, "err", err)
		return nil, err
	}
	return nil, nil
}

// takeEnvelope checks and stores an envelope as it came over the wire.
func (m *Machine) takeEnvelope(in wire.CtlEnvelope) error {
	if m.Team() == "" {
		return errNoTeam
	}
	var e sealed.Envelope
	if err := json.Unmarshal(in.Envelope, &e); err != nil {
		return errors.New("the envelope is not valid JSON")
	}
	if e.Env != in.Env || e.Version != in.Version {
		return errors.New("the envelope is not the one its message names")
	}
	if err := m.checkEnvelope(e); err != nil {
		return err
	}
	return m.storeEnvelope(e)
}

// checkEnvelope checks e against the team's current env.set record for
// its environment: the version and hash an admin signed, with this
// machine among the recipients.
func (m *Machine) checkEnvelope(e sealed.Envelope) error {
	var err error
	m.log.View(func(st *trust.State) {
		me, ok := m.self(st)
		if !ok {
			err = errRemoved
			return
		}
		env, ok := st.Env(e.Env)
		switch {
		case !ok:
			err = fmt.Errorf("the team has no environment %s", e.Env)
		case env.Version != e.Version || env.SHA256 != e.Hash() || !slices.Equal(env.Recipients, e.Recipients):
			err = fmt.Errorf("the envelope isn't environment %s's current one (version %d)", e.Env, env.Version)
		case !slices.Contains(env.Recipients, me.Key.ID()):
			err = fmt.Errorf("environment %s isn't sealed to this machine", e.Env)
		}
	})
	return err
}

// Secrets is node.Options.Secrets: environment env's values for owner's
// container, opened in memory from the stored envelope after checking it
// against the current env.set record. Without a current one it fetches
// the envelope from the control plane, if the machine has one. Whether
// owner may use env is [Machine.Authorize]'s question, not this one's. A
// team base (owner "") is refused for now. Errors carry no values.
func (m *Machine) Secrets(ctx context.Context, owner, env string) (map[string]string, error) {
	if owner == "" {
		return nil, errors.New("a team base can't use an environment yet")
	}
	if trust.AgentOnlyEnv(env) {
		return nil, fmt.Errorf("environment %s is for displacer itself and never goes into a container", env)
	}
	return m.open(ctx, env)
}

// open opens environment env in memory: the stored envelope if it is
// current, else a fresh one from the control plane.
func (m *Machine) open(ctx context.Context, env string) (map[string]string, error) {
	if m.Team() == "" {
		return nil, errNoTeam
	}
	e, err := m.loadEnvelope(env)
	if err == nil {
		err = m.checkEnvelope(e)
	}
	if err != nil {
		if e, err = m.fetchEnvelope(ctx, env); err != nil {
			return nil, err
		}
	}
	vals, err := sealed.Open(e, m.key.BoxPrivate())
	if err != nil {
		return nil, fmt.Errorf("environment %s: %w", env, err)
	}
	return vals, nil
}

// fetchEnvelope gets env's envelope from the control plane, checks it and
// stores it. With no control plane it says the machine has none.
func (m *Machine) fetchEnvelope(ctx context.Context, env string) (sealed.Envelope, error) {
	m.mu.Lock()
	ctl := m.ctl
	m.mu.Unlock()
	if ctl == nil {
		return sealed.Envelope{}, fmt.Errorf("this machine has no current envelope for environment %s; an admin's device sends it", env)
	}
	c, err := ctl(ctx)
	if err != nil {
		return sealed.Envelope{}, fmt.Errorf("environment %s: control plane: %w", env, err)
	}
	got, err := control.Client{C: c}.EnvGet(ctx, m.Team(), env)
	if err != nil {
		return sealed.Envelope{}, fmt.Errorf("environment %s: control plane: %w", env, err)
	}
	if err := m.takeEnvelope(got); err != nil {
		return sealed.Envelope{}, fmt.Errorf("environment %s: %w", env, err)
	}
	return m.loadEnvelope(env)
}

// fetchMissing gets every environment sealed to this machine that it has
// no current envelope for. Failures are logged; the next round retries.
func (m *Machine) fetchMissing(ctx context.Context) {
	var want []string
	m.log.View(func(st *trust.State) {
		me, ok := m.self(st)
		if !ok {
			return
		}
		for _, env := range st.Envs() {
			if slices.Contains(env.Recipients, me.Key.ID()) {
				want = append(want, env.Name)
			}
		}
	})
	for _, env := range want {
		if e, err := m.loadEnvelope(env); err == nil && m.checkEnvelope(e) == nil {
			continue
		}
		if _, err := m.fetchEnvelope(ctx, env); err != nil {
			m.o.Log.Info("fetch envelope", "env", env, "err", err)
		}
	}
}

// dropStale deletes stored envelopes whose env.set changed or went.
func (m *Machine) dropStale() {
	for _, env := range m.storedEnvs() {
		e, err := m.loadEnvelope(env)
		if err == nil {
			err = m.checkEnvelope(e)
		}
		if err == nil {
			continue
		}
		if rerr := os.Remove(m.envelopePath(env)); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			m.o.Log.Warn("remove stale envelope", "env", env, "err", rerr)
			continue
		}
		m.o.Log.Info("dropped stale envelope", "env", env)
	}
}
