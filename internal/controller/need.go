package controller

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// A person or coding agent says what they are about to do with a service
// (Need) rather than where it should run, and displacer places it: editing
// or debugging wants it on this machine, built from this checkout; a load
// test wants it off this machine and off the team's shared server. Done
// puts it back as it was. While a service is needed, advice leaves it
// alone.

// Intents.
const (
	IntentEdit     = "edit"
	IntentDebug    = "debug"
	IntentLoadTest = "loadtest"
)

// Need is a service someone is working on, and what to undo when they're
// done. Saved in state.json.
type Need struct {
	Intent string    `json:"intent"`
	Was    string    `json:"was,omitempty"`    // the node it ran on before
	Forked bool      `json:"forked,omitempty"` // Need forked it (overlay)
	Own    bool      `json:"own,omitempty"`    // Need gave it its own server (team-shared)
	Away   *Away     `json:"away,omitempty"`   // what `offline` had noted for it, restored by Done
	At     time.Time `json:"at"`
}

// NeedResult is what Need or Done did.
type NeedResult struct {
	Service string   `json:"service"`
	Intent  string   `json:"intent,omitempty"`
	Did     []string `json:"did,omitempty"`
	Notes   []string `json:"notes,omitempty"`
}

// Need places svc for intent and remembers how to put it back.
func (c *Controller) Need(ctx context.Context, svc, intent string) (NeedResult, error) {
	s := c.proj.Services[svc]
	if s == nil {
		return NeedResult{}, fmt.Errorf("unknown service %q", svc)
	}
	switch intent {
	case IntentEdit, IntentDebug, IntentLoadTest:
	default:
		return NeedResult{}, fmt.Errorf("intent must be edit, debug or loadtest, got %q", intent)
	}
	c.mu.RLock()
	rec, again := c.needs[svc]
	forked := c.forks[svc]
	at := c.placement[svc]
	away, isAway := c.away[svc]
	c.mu.RUnlock()
	if !again {
		rec = Need{Was: at, At: time.Now()}
		if isAway {
			rec.Away = &away
		}
		if c.IsOverlay() && !forked {
			rec.Was = ""
		}
	}
	rec.Intent = intent
	res := NeedResult{Service: svc, Intent: intent}
	local := c.localName()
	var err error
	switch {
	case intent == IntentLoadTest:
		err = c.needLoadTest(ctx, svc, &rec, &res)
	case c.IsOverlay() && !forked:
		var pr PlaceResult
		if pr, err = c.Fork(ctx, svc, local); err == nil {
			rec.Forked = true
			res.Did = append(res.Did, "forked "+svc+" on this machine, built from this worktree")
			res.Notes = append(res.Notes, pr.Notes...)
		}
	case at != local:
		var pr PlaceResult
		if pr, err = c.Place(ctx, svc, local); err == nil {
			res.Did = append(res.Did, "moved "+svc+" from "+at+" to this machine")
			res.Notes = append(res.Notes, pr.Notes...)
		}
	default:
		res.Did = append(res.Did, svc+" already runs on this machine")
	}
	if err != nil {
		return res, err
	}
	if intent == IntentEdit && s.Build == nil {
		res.Notes = append(res.Notes, svc+" runs an image, not code from this checkout: editing it means changing the compose file")
	}
	c.mu.Lock()
	c.needs[svc] = rec
	c.mu.Unlock()
	c.say(Event{Kind: KindNeed, Service: svc, Step: string(intent)}, "%s: needed for %s", svc, intent)
	res.Notes = append(res.Notes, "when finished, put "+svc+" back: `displacer done "+svc+"` (displacer_done)")
	return res, c.saveState()
}

// needLoadTest gives svc room of its own: its own server instead of the
// team's shared one, else a fork or a move to the server, off this machine.
func (c *Controller) needLoadTest(ctx context.Context, svc string, rec *Need, res *NeedResult) error {
	c.mu.RLock()
	forked, at := c.forks[svc], c.placement[svc]
	shared := !c.IsOverlay() && c.defaults.Shared(svc) && !c.own[svc]
	c.mu.RUnlock()
	if c.remote == "" {
		return errors.New("a load test needs a server to run on, and the team has none")
	}
	switch {
	case shared:
		pr, err := c.PlaceWith(ctx, svc, c.remote, PlaceOptions{Own: true})
		if err != nil {
			return err
		}
		rec.Own = true
		res.Did = append(res.Did, fmt.Sprintf("gave %s its own server on %s, off the team's shared one", svc, c.remote))
		res.Notes = append(res.Notes, pr.Notes...)
	case c.IsOverlay() && !forked:
		pr, err := c.Fork(ctx, svc, c.remote)
		if err != nil {
			return err
		}
		rec.Forked = true
		res.Did = append(res.Did, fmt.Sprintf("forked %s on %s, so the test doesn't load the base's", svc, c.remote))
		res.Notes = append(res.Notes, pr.Notes...)
	case at != c.remote:
		pr, err := c.Place(ctx, svc, c.remote)
		if err != nil {
			return err
		}
		res.Did = append(res.Did, fmt.Sprintf("moved %s to %s, off this machine", svc, c.remote))
		res.Notes = append(res.Notes, pr.Notes...)
	default:
		res.Did = append(res.Did, svc+" already runs on "+c.remote)
	}
	return nil
}

// Done puts svc back as it was before Need.
// A fork that's dropped isn't pinned, since the branch may still want it
// forked: that's left to sync. Moving a service back can look like coming
// home (`offline`), so what was noted before Need is put back, and `online`
// does only what it would have.
func (c *Controller) Done(ctx context.Context, svc string) (NeedResult, error) {
	c.mu.RLock()
	rec, ok := c.needs[svc]
	at := c.placement[svc]
	c.mu.RUnlock()
	if !ok {
		return NeedResult{}, fmt.Errorf("%s isn't marked as needed", svc)
	}
	res := NeedResult{Service: svc}
	var err error
	switch {
	case rec.Forked:
		if err = c.Unfork(ctx, svc); err == nil {
			c.mu.Lock()
			delete(c.pinned, svc)
			c.mu.Unlock()
			res.Did = append(res.Did, svc+" uses the base's copy again")
		}
	case rec.Own:
		var pr PlaceResult
		if pr, err = c.PlaceWith(ctx, svc, rec.Was, PlaceOptions{Shared: true}); err == nil {
			res.Did = append(res.Did, svc+" is back on the team's shared server")
			res.Notes = append(res.Notes, pr.Notes...)
		}
	case rec.Was != "" && rec.Was != at:
		var pr PlaceResult
		if pr, err = c.Place(ctx, svc, rec.Was); err == nil {
			res.Did = append(res.Did, "moved "+svc+" back to "+rec.Was)
			res.Notes = append(res.Notes, pr.Notes...)
		}
	default:
		res.Did = append(res.Did, svc+" stays where it is")
	}
	if err != nil {
		return res, err
	}
	c.mu.Lock()
	delete(c.needs, svc)
	if rec.Away != nil {
		c.away[svc] = *rec.Away
	} else {
		delete(c.away, svc)
	}
	c.mu.Unlock()
	c.say(Event{Kind: KindNeed, Service: svc, Step: string(rec.Intent), Outcome: OutcomeDone}, "%s: done (%s)", svc, rec.Intent)
	return res, c.saveState()
}

// Needs lists the services someone is working on.
func (c *Controller) Needs() map[string]Need {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]Need, len(c.needs))
	for k, v := range c.needs {
		out[k] = v
	}
	return out
}
