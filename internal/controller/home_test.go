package controller

import (
	"context"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

// awaySetup is moveSetup with api and db running on box instead.
func awaySetup(t *testing.T) (*Controller, *callLog, map[string]*recNode) {
	t.Helper()
	c, log, nodes := moveSetup(t)
	nodes["box"].volumes = map[string]wire.VolumeState{"dx_demo_dbdata": {Exists: true, Size: 5000}}
	c.placement = map[string]string{"db": "box", "api": "box"}
	c.running = map[string]bool{"box/db": true, "box/api": true}
	c.used = map[string]bool{"box": true}
	return c, log, nodes
}

func callsTo(log *callLog, n string) []string {
	log.mu.Lock()
	defer log.mu.Unlock()
	var out []string
	for _, c := range log.calls {
		if strings.HasPrefix(c, n+":") {
			out = append(out, c)
		}
	}
	return out
}

func TestHome_ServerGone_ServicesStartHereAndServerIsOwed(t *testing.T) {
	t.Parallel()
	c, log, nodes := awaySetup(t)
	nodes["box"].gone = true

	res := c.Home(context.Background())

	if len(res.Failed) > 0 || len(res.Moved) != 2 {
		t.Fatalf("home: %+v", res)
	}
	if !slices.Equal(res.Unreachable, []string{"box"}) {
		t.Errorf("unreachable = %v", res.Unreachable)
	}
	for _, svc := range []string{"api", "db"} {
		if got := c.placementOf(svc); got != "laptop" {
			t.Errorf("%s on %s, want laptop", svc, got)
		}
	}
	if got := callsTo(log, "laptop"); !slices.Contains(got, "laptop:run db") || !slices.Contains(got, "laptop:run api") {
		t.Errorf("laptop calls: %v", got)
	}
	away := c.AwayFrom()
	if away["db"].From != "box" || !slices.Equal(away["db"].Left, []string{"dx_demo_dbdata"}) {
		t.Errorf("db away = %+v", away["db"])
	}
	if away["api"].From != "box" || len(away["api"].Left) != 0 {
		t.Errorf("api away = %+v", away["api"])
	}
	if !slices.Equal(c.Owed(), []string{"box"}) {
		t.Errorf("owed = %v", c.Owed())
	}
	var notes []string
	for _, m := range res.Moved {
		notes = append(notes, m.Notes...)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "own copy") {
		t.Errorf("notes = %q, want one on db's data", notes)
	}
}

func TestSettle_ServerBack_TidiesItAndOwesNothing(t *testing.T) {
	t.Parallel()
	c, log, nodes := awaySetup(t)
	nodes["box"].gone = true
	c.Home(context.Background())
	nodes["box"].gone = false

	c.Settle(context.Background(), "box")

	if got := callsTo(log, "box"); !slices.Contains(got, "box:teardown") {
		t.Errorf("box wasn't torn down: %v", got)
	}
	if slices.ContainsFunc(callsTo(log, "box"), func(s string) bool { return strings.HasPrefix(s, "box:rmvol") }) {
		t.Error("settling removed a volume: that's data")
	}
	if len(c.Owed()) != 0 {
		t.Errorf("still owed: %v", c.Owed())
	}
	if len(c.AwayFrom()) != 2 {
		t.Errorf("settling forgot where services came from: %v", c.AwayFrom())
	}
}

func TestReturn_ServerBack_KeepsItsOldCopyThenMovesBack(t *testing.T) {
	t.Parallel()
	c, log, nodes := awaySetup(t)
	nodes["box"].gone = true
	c.Home(context.Background())
	nodes["box"].gone = false
	c.Settle(context.Background(), "box")
	stamp := c.AwayFrom()["db"].Since.Format("20060102-1504")

	res := c.Return(context.Background())

	if len(res.Failed) > 0 {
		t.Fatalf("return: %+v", res)
	}
	box := callsTo(log, "box")
	kept := "box:rename dx_demo_dbdata dx_demo_dbdata_before_" + stamp
	i, j := slices.Index(box, kept), slices.Index(box, "box:expect dx_demo_dbdata from laptop")
	if i < 0 || j < 0 || i > j {
		t.Errorf("box's old copy must be kept before laptop's data comes: %v", box)
	}
	for _, svc := range []string{"api", "db"} {
		if got := c.placementOf(svc); got != "box" {
			t.Errorf("%s on %s, want box", svc, got)
		}
	}
	if len(c.AwayFrom()) != 0 {
		t.Errorf("still away: %v", c.AwayFrom())
	}
}

func TestReturn_ServerStillGone_StaysHere(t *testing.T) {
	t.Parallel()
	c, _, nodes := awaySetup(t)
	nodes["box"].gone = true
	c.Home(context.Background())

	res := c.Return(context.Background())

	if len(res.Failed) != 2 || len(res.Moved) != 0 {
		t.Fatalf("return: %+v", res)
	}
	if got := c.placementOf("db"); got != "laptop" {
		t.Errorf("db on %s, want laptop", got)
	}
}

func TestHome_ServerAnswers_MovesWithDataAndRemembers(t *testing.T) {
	t.Parallel()
	c, log, _ := awaySetup(t)

	res := c.Home(context.Background())

	if len(res.Failed) > 0 || len(res.Unreachable) > 0 {
		t.Fatalf("home: %+v", res)
	}
	if !slices.Contains(callsTo(log, "box"), "box:send dx_demo_dbdata to laptop") {
		t.Errorf("db's data didn't come: %v", callsTo(log, "box"))
	}
	if a := c.AwayFrom()["db"]; a.From != "box" || len(a.Left) != 0 {
		t.Errorf("db away = %+v", a)
	}
	if len(c.Owed()) != 0 {
		t.Errorf("owed = %v", c.Owed())
	}
}

// TestPlace_ShiftHere_NotAway shifts services from a server that answers
// to this machine by hand. That is an ordinary move, not going home:
// neither must show as offline from the server.
func TestPlace_ShiftHere_NotAway(t *testing.T) {
	t.Parallel()
	for _, svc := range []string{"api", "db"} { // without data and with it
		t.Run(svc, func(t *testing.T) {
			t.Parallel()
			c, _, _ := awaySetup(t)
			// KeepAside as going home does: laptop already holds a copy of db.
			if _, err := c.PlaceWith(context.Background(), svc, "laptop", PlaceOptions{KeepAside: true}); err != nil {
				t.Fatal(err)
			}
			if a, ok := c.AwayFrom()[svc]; ok {
				t.Fatalf("%s away after a shift here: %+v", svc, a)
			}
		})
	}
}
