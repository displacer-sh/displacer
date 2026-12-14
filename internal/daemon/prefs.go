package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"displacer.sh/displacer/internal/statefile"
)

// Prefs are what the person chose in the UI that the daemon keeps for
// every client (the app's window, the menu bar): the projects they pinned, in
// their order, and when they last looked at what happened. It is state
// displacer writes for itself, not a setting: prefs.json in the config
// directory, beside projects.json. Dismissed is the explanations they
// closed, by name (the Map's "map-worktrees"). LastLooked is when they
// last looked at everything that happened (the menu bar's panel, Activity
// for every project); Looked is when they last looked at one project's.
type Prefs struct {
	Pinned     []string             `json:"pinned"`
	LastLooked time.Time            `json:"lastLooked,omitzero"`
	Looked     map[string]time.Time `json:"looked,omitempty"`
	Dismissed  []string             `json:"dismissed,omitempty"`
}

// LookedAt is when the person last looked at project's events: the later
// of its own look and their look at everything.
func (p Prefs) LookedAt(project string) time.Time {
	if t := p.Looked[project]; t.After(p.LastLooked) {
		return t
	}
	return p.LastLooked
}

// PrefsChange is a change to Prefs, as POST /v1/prefs takes it. Pin adds a
// project at the end of the pins, Unpin takes one out, Pinned (when set)
// replaces the list (a reorder), Looked notes when the person looked, and
// Dismiss notes an explanation closed.
type PrefsChange struct {
	Pin     string    `json:"pin,omitempty"`
	Unpin   string    `json:"unpin,omitempty"`
	Pinned  *[]string `json:"pinned,omitempty"`
	Looked  Looked    `json:"looked,omitempty" tstype:"boolean | { [project: string]: string }"`
	Dismiss string    `json:"dismiss,omitempty"`
}

// Looked is when the person looked at what happened, by project: "" is
// every project, and a zero time is now. In JSON it is either an object of
// project to RFC 3339 time, or true for {"": now} (the form older clients,
// the menu bar's among them, send).
type Looked map[string]time.Time

// LookedNow is Looked's true: everything, now.
var LookedNow = Looked{"": time.Time{}}

// UnmarshalJSON takes true, false, null or an object.
func (l *Looked) UnmarshalJSON(b []byte) error {
	switch string(b) {
	case "true":
		*l = Looked{"": time.Time{}}
		return nil
	case "false", "null":
		*l = nil
		return nil
	}
	var m map[string]time.Time
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("looked: want true or {project: time}: %w", err)
	}
	*l = m
	return nil
}

// prefsPath is prefs.json in the config directory.
func (d *Daemon) prefsPath() string { return filepath.Join(d.cfg.Dir, "prefs.json") }

// Prefs reads the person's prefs; none yet is the zero Prefs.
func (d *Daemon) Prefs() (Prefs, error) {
	return readPrefs(d.prefsPath())
}

// Pinned is the pinned projects in their order, for the sidebar and
// Overview; nil when the prefs can't be read.
func (d *Daemon) Pinned() []string {
	p, err := d.Prefs()
	if err != nil {
		d.log.Warn("read prefs", "path", d.prefsPath(), "err", err)
		return nil
	}
	return p.Pinned
}

// LastLooked is when the person last looked at what happened (Activity,
// the menu bar's panel); zero when never, or unreadable.
func (d *Daemon) LastLooked() time.Time {
	p, err := d.Prefs()
	if err != nil {
		return time.Time{}
	}
	return p.LastLooked
}

// MarkLooked notes that the person looked now.
func (d *Daemon) MarkLooked() error {
	_, err := d.ChangePrefs(PrefsChange{Looked: LookedNow})
	return err
}

// SetPin pins or unpins a project.
func (d *Daemon) SetPin(project string, on bool) error {
	c := PrefsChange{Unpin: project}
	if on {
		c = PrefsChange{Pin: project}
	}
	_, err := d.ChangePrefs(c)
	return err
}

// ChangePrefs applies a change and saves it, answering the prefs as they
// are now. Writes are serialised on the daemon's lock and land whole (a
// temporary file renamed over the old), so a reader never sees half.
func (d *Daemon) ChangePrefs(c PrefsChange) (Prefs, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, err := readPrefs(d.prefsPath())
	if err != nil {
		return Prefs{}, err
	}
	if p, err = p.apply(c, time.Now()); err != nil {
		return Prefs{}, err
	}
	return p, writePrefs(d.prefsPath(), p)
}

// apply is c applied to p.
func (p Prefs) apply(c PrefsChange, now time.Time) (Prefs, error) {
	for _, n := range []string{c.Pin, c.Unpin} {
		if strings.TrimSpace(n) != n {
			return p, fmt.Errorf("project name %q has spaces at an end", n)
		}
	}
	if c.Pinned != nil {
		p.Pinned = nil
		for _, n := range *c.Pinned {
			if n != "" && !slices.Contains(p.Pinned, n) {
				p.Pinned = append(p.Pinned, n)
			}
		}
	}
	if c.Unpin != "" {
		p.Pinned = slices.DeleteFunc(slices.Clone(p.Pinned), func(n string) bool { return n == c.Unpin })
	}
	if c.Pin != "" && !slices.Contains(p.Pinned, c.Pin) {
		p.Pinned = append(slices.Clone(p.Pinned), c.Pin)
	}
	for project, t := range c.Looked {
		if t.IsZero() || t.After(now) {
			t = now
		}
		t = t.UTC().Truncate(time.Second)
		if project == "" {
			p.LastLooked = t
			continue
		}
		looked := maps.Clone(p.Looked)
		if looked == nil {
			looked = map[string]time.Time{}
		}
		looked[project] = t
		p.Looked = looked
	}
	if c.Dismiss != "" && !slices.Contains(p.Dismissed, c.Dismiss) {
		p.Dismissed = append(slices.Clone(p.Dismissed), c.Dismiss)
	}
	return p, nil
}

// readPrefs reads the prefs at path; none yet is the zero Prefs.
func readPrefs(path string) (Prefs, error) {
	var p Prefs
	if _, err := statefile.V1.Load(path, &p); err != nil {
		return Prefs{}, err
	}
	return p, nil
}

// writePrefs saves p at path, with an empty list for no pins.
func writePrefs(path string, p Prefs) error {
	if p.Pinned == nil {
		p.Pinned = []string{}
	}
	return statefile.V1.Save(path, p, 0o600)
}

// prefsRoutes: GET /v1/prefs reads the prefs; POST /v1/prefs changes them
// (a PrefsChange) and answers them as they are now.
func prefsRoutes(mux *http.ServeMux, d prefsSource) {
	get(mux, "/v1/prefs", func(*http.Request) (any, error) {
		p, err := d.Prefs()
		if p.Pinned == nil {
			p.Pinned = []string{}
		}
		return p, err
	})
	mux.HandleFunc("POST /v1/prefs", func(w http.ResponseWriter, r *http.Request) {
		var c PrefsChange
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			writeJSON(w, nil, err)
			return
		}
		p, err := d.ChangePrefs(c)
		writeJSON(w, p, err)
	})
}

// prefsSource is what prefsRoutes needs: *Daemon, or the demo world.
type prefsSource interface {
	Prefs() (Prefs, error)
	ChangePrefs(c PrefsChange) (Prefs, error)
}

// Prefs reads the daemon's prefs over its socket.
func (cl *Client) Prefs(ctx context.Context) (Prefs, error) {
	var p Prefs
	err := cl.do(ctx, http.MethodGet, "/v1/prefs", nil, &p)
	return p, err
}

// ChangePrefs changes the daemon's prefs over its socket.
func (cl *Client) ChangePrefs(ctx context.Context, c PrefsChange) (Prefs, error) {
	var p Prefs
	err := cl.do(ctx, http.MethodPost, "/v1/prefs", c, &p)
	return p, err
}
