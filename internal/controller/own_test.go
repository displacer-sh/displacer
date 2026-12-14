package controller

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/defaults"
	"displacer.sh/displacer/internal/wire"
)

// dbBox is an agent with Postgres databases (name -> content) that dumps
// and restores them, answers the team's list and runs psql.
type dbBox struct {
	*sharedDBNode
	team     string
	dbs      map[string]string
	branches []string // the owner's worktree databases on the team's server
}

func newDBBox(name string, log *callLog, sh wire.SharedServer) *dbBox {
	return &dbBox{sharedDBNode: &sharedDBNode{teamNode: &teamNode{recNode: &recNode{name: name, log: log}, res: sh}},
		team: sh.Team, dbs: map[string]string{}}
}

func (n *dbBox) Team(context.Context) (string, error) { return n.team, nil }

func (n *dbBox) DumpDB(_ context.Context, p wire.DBStream, w io.Writer) error {
	call := "dump " + p.Database
	if p.Shared {
		call += " (team)"
	}
	if p.Main {
		call += " (main)"
	}
	if err := n.do(call); err != nil {
		return err
	}
	_, err := io.WriteString(w, n.dbs[p.Database])
	return err
}

func (n *dbBox) RestoreDB(_ context.Context, p wire.DBStream, r io.Reader) (wire.DBRestored, error) {
	call := "restore " + p.Database
	if p.Shared {
		call += " (team)"
	}
	if err := n.do(call); err != nil {
		return wire.DBRestored{}, err
	}
	b, err := io.ReadAll(r)
	var res wire.DBRestored
	if old := n.dbs[p.Database]; old != "" {
		res.Kept = p.Database + "_kept_x"
		n.dbs[res.Kept] = old
	}
	n.dbs[p.Database] = string(b)
	return res, err
}

func (n *dbBox) SharedDatabase(ctx context.Context, p wire.SharedDatabaseParams) (wire.SharedDatabase, error) {
	if p.Op == wire.SharedList {
		return wire.SharedDatabase{Databases: n.branches}, nil
	}
	return n.sharedDBNode.SharedDatabase(ctx, p)
}

// Exec answers psql's list of databases on this person's own server.
func (n *dbBox) Exec(_ context.Context, p wire.ExecParams) (wire.ExecResult, error) {
	var names []string
	for k := range n.dbs {
		names = append(names, k)
	}
	slices.Sort(names)
	return wire.ExecResult{Stdout: strings.Join(append(names, "postgres"), "\n")}, nil
}

// ownSetup is a base with db (share: team) on box, and api using it on
// the laptop; box2 is another agent on the same team.
func ownSetup(t *testing.T, onTeam bool) (*Controller, *callLog, map[string]*dbBox) {
	t.Helper()
	log := &callLog{}
	boxes := map[string]*dbBox{"box": newDBBox("box", log, acme), "box2": newDBBox("box2", log, acme)}
	nodes := teamNodes{"laptop": &teamNode{recNode: &recNode{name: "laptop", log: log}}, "box": boxes["box"], "box2": boxes["box2"]}
	p := dbProject(compose.ModeCopy)
	p.Dir = t.TempDir()
	p.Services["db"].Image = "postgres:18"
	c := New(Deps{Project: p, Nodes: nodes, Defaults: &defaults.File{
		Services: map[string]string{"db": "remote"}, Share: map[string]string{"db": defaults.ShareTeam}}})
	c.placement = map[string]string{"db": "box", "api": "laptop", "worker": "laptop", "web": "laptop", "cron": "laptop"}
	c.running = map[string]bool{"box/db": true, "laptop/api": true}
	c.used = map[string]bool{"laptop": true, "box": true}
	if onTeam {
		c.shared["db"] = acme
	} else {
		c.own["db"] = true
	}
	return c, log, boxes
}

func TestPlaceWith_Own_CopiesYourDatabasesToYourOwnServer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		to     string
		onto   string
		opts   PlaceOptions
		wantTo string
	}{
		{"--own where it is", "", "box", PlaceOptions{Own: true}, "box"},
		{"--own on another agent", "box2", "box2", PlaceOptions{Own: true}, "box2"},
		{"moved off the team's server: your own", "box2", "box2", PlaceOptions{}, "box2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, log, boxes := ownSetup(t, true)
			box := boxes["box"]
			box.dbs[acme.Database] = "mine"
			box.dbs[acme.Database+"__feat_x"] = "branch"
			box.branches = []string{acme.Database + "__feat_x", acme.Database + "__feat_x_kept_20261208_101010"}
			res, err := c.PlaceWith(context.Background(), "db", tt.to, tt.opts)
			if err != nil {
				t.Fatalf("%v (calls %v)", err, log.calls)
			}
			onto := boxes[tt.onto]
			if onto.dbs["app"] != "mine" || onto.dbs["app__feat_x"] != "branch" {
				t.Errorf("own server on %s holds %v", tt.onto, onto.dbs)
			}
			if _, ok := onto.dbs["app__feat_x_kept_20261208_101010"]; ok {
				t.Error("copied a database kept aside")
			}
			if box.dbs[acme.Database] != "mine" {
				t.Error("changed the team's copy")
			}
			if !c.isOwnChoice("db") || c.placementOf("db") != tt.wantTo || res.To != tt.wantTo {
				t.Errorf("own %v, placement %s, result %+v", c.isOwnChoice("db"), c.placementOf("db"), res)
			}
			if _, ok := c.sharedOf("db"); ok {
				t.Error("still on the team's server")
			}
			got := strings.Join(log.calls, "\n")
			for _, w := range []string{"laptop:stop api", "box:dump " + acme.Database + " (team)", "box:stop db", tt.onto + ":run db", tt.onto + ":restore app", "laptop:run api"} {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in:\n%s", w, got)
				}
			}
			if strings.Index(got, "box:dump") > strings.Index(got, "box:stop db") {
				t.Errorf("left the team's server before the dump:\n%s", got)
			}
			if strings.Index(got, tt.onto+":restore app") > strings.Index(got, "laptop:run api") {
				t.Errorf("api started before its data was there:\n%s", got)
			}
		})
	}
}

func TestPlaceWith_Shared_CopiesBackKeepingTheOlder(t *testing.T) {
	t.Parallel()
	c, log, boxes := ownSetup(t, false)
	box := boxes["box"]
	box.dbs["app"] = "load-tested"
	box.dbs["app__feat_x"] = "branch"
	box.dbs["app_kept_20261208_101010"] = "older"
	box.dbs[acme.Database] = "stale"
	res, err := c.PlaceWith(context.Background(), "db", "", PlaceOptions{Shared: true})
	if err != nil {
		t.Fatalf("%v (calls %v)", err, log.calls)
	}
	if box.dbs[acme.Database] != "load-tested" || box.dbs[acme.Database+"__feat_x"] != "branch" {
		t.Errorf("team's server holds %v", box.dbs)
	}
	if box.dbs[acme.Database+"_kept_x"] != "stale" {
		t.Error("the older copy wasn't kept")
	}
	if !slices.ContainsFunc(res.Notes, func(n string) bool { return strings.Contains(n, "kept as "+acme.Database+"_kept_x") }) {
		t.Errorf("notes %q don't say what was kept", res.Notes)
	}
	if strings.Contains(strings.Join(log.calls, "\n"), "dump app_kept_") {
		t.Errorf("copied a database kept aside: %v", log.calls)
	}
	if c.isOwnChoice("db") {
		t.Error("still own")
	}
	if sh, ok := c.sharedOf("db"); !ok || sh.Team != "acme" {
		t.Errorf("shared = %+v, %v", sh, ok)
	}
}

func TestPlaceWith_OwnOrShared_RefusesWhatItCannotDo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		onTeam bool
		to     string
		opts   PlaceOptions
		want   string
	}{
		{"--own when it's already yours", false, "", PlaceOptions{Own: true}, "isn't on a team's server"},
		{"--team when it's already the team's", true, "", PlaceOptions{Shared: true}, "already uses the team's server"},
		{"--team onto this machine", false, "laptop", PlaceOptions{Shared: true}, "runs on an agent"},
		{"both", true, "", PlaceOptions{Own: true, Shared: true}, "not both"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, log, _ := ownSetup(t, tt.onTeam)
			_, err := c.PlaceWith(context.Background(), "db", tt.to, tt.opts)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if slices.ContainsFunc(log.calls, func(s string) bool { return strings.Contains(s, "stop") }) {
				t.Errorf("stopped something: %v", log.calls)
			}
		})
	}
}

func TestPlaceWith_OwnInWorktree_ForksWithTheBranchCopy(t *testing.T) {
	t.Parallel()
	base, log, boxes := ownSetup(t, true)
	box := boxes["box"]
	branch := acme.Database + "__feat_x"
	box.dbs[branch] = "branch"
	o := New(Deps{Project: dbProject(compose.ModeCopy), Base: base, Nodes: base.nodes})
	o.proj.Dir = t.TempDir()
	o.ident.Instance = "feat-x"
	o.forks["api"] = true
	o.placement = map[string]string{"api": "laptop"}
	o.dbs["db"] = branch

	if _, err := o.PlaceWith(context.Background(), "db", "box2", PlaceOptions{Own: true}); err != nil {
		t.Fatalf("%v (calls %v)", err, log.calls)
	}
	if boxes["box2"].dbs["app"] != "branch" || !o.isOwnChoice("db") || !o.forked("db") {
		t.Errorf("own %v, box2 holds %v", o.isOwnChoice("db"), boxes["box2"].dbs)
	}
	if _, ok := base.sharedOf("db"); !ok {
		t.Error("the base left the team's server")
	}

	boxes["box2"].dbs["app"] = "load-tested"
	if _, err := o.PlaceWith(context.Background(), "db", "", PlaceOptions{Shared: true}); err != nil {
		t.Fatalf("%v (calls %v)", err, log.calls)
	}
	if box.dbs[branch] != "load-tested" || box.dbs[branch+"_kept_x"] != "branch" || o.forked("db") {
		t.Errorf("forked %v, box holds %v", o.forked("db"), box.dbs)
	}
}

func TestPlaceWith_OwnCopyFails_BackOnTheTeamsServer(t *testing.T) {
	t.Parallel()
	c, log, boxes := ownSetup(t, true)
	boxes["box"].dbs[acme.Database] = "mine"
	boxes["box2"].failOn = "restore"
	_, err := c.PlaceWith(context.Background(), "db", "box2", PlaceOptions{Own: true})
	if err == nil || !strings.Contains(err.Error(), "back where it was") {
		t.Fatalf("err = %v", err)
	}
	if c.isOwnChoice("db") || c.placementOf("db") != "box" {
		t.Errorf("own %v, placement %s", c.isOwnChoice("db"), c.placementOf("db"))
	}
	if _, ok := c.sharedOf("db"); !ok {
		t.Error("not back on the team's server")
	}
	got := strings.Join(log.calls, "\n")
	for _, w := range []string{"box2:stop db", "box:share db", "laptop:run api"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
	if boxes["box"].dbs[acme.Database] != "mine" {
		t.Error("the team's copy changed")
	}
}
