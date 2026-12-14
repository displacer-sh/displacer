package daemon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/controller"
)

// A log written before events were structured, beside one written now:
// paging reads both, newest first, the older lines upgraded.
func TestEventHistory_OldAndNewLines_PagesUpgraded(t *testing.T) {
	cfg := config.Config{Dir: t.TempDir(), Events: config.Events{MaxAge: time.Hour, MaxSize: 1 << 20}}
	if err := os.MkdirAll(cfg.EventsDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	t0 := time.Now().Add(-time.Minute).UTC()
	at := func(s int) string { return t0.Add(time.Duration(s) * time.Second).Format(time.RFC3339Nano) }
	old := `{"node":"laptop","time":"` + at(0) + `","project":"shop","message":"coding agent cursor connected"}
{"node":"laptop","time":"` + at(1) + `","project":"shop","message":"api: moving to devbox"}
{"node":"laptop","time":"` + at(2) + `","project":"shop","message":"api: now on devbox (2s)","change":{"kind":"move","service":"api","to":"devbox","outcome":"done"}}
not json, a line cut short
{"node":"laptop","time":"` + at(3) + `","project":"atlas","message":"web is running on laptop"}
{"node":"laptop","time":"` + at(4) + `","message":"linked to agent devbox (direct)"}
`
	if err := os.WriteFile(filepath.Join(cfg.EventsDir(), "events-20260101T000000.000000000Z.jsonl"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	d := testDaemon(t)
	d.cfg, d.nodeName = cfg, "laptop"
	d.openEvents()
	defer d.closeEvents()
	d.publish(controller.Event{Time: t0.Add(5 * time.Second), Project: "shop.x", Message: "called", Kind: controller.KindCall, Agent: "codex",
		Call: &controller.Call{Agent: "codex", Tool: "displacer_status"}})
	d.publish(controller.Event{Time: t0.Add(6 * time.Second), Project: "shop.x", Message: "db: forking onto devbox",
		Kind: controller.KindFork, Service: "db", To: "devbox", Outcome: controller.OutcomeStarted})

	p, err := d.EventHistory(HistoryQuery{Project: "shop", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Events) != 2 || !p.More || p.Events[0].Kind != controller.KindFork || p.Events[1].Kind != controller.KindMove ||
		p.Events[1].Outcome != controller.OutcomeDone || p.Events[1].Change != nil {
		t.Fatalf("first page = %+v", p)
	}
	p, err = d.EventHistory(HistoryQuery{Project: "shop", Limit: 2, Before: p.Events[1].Time})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Events) != 2 || p.More || p.Events[0].Kind != controller.KindMove || p.Events[0].Outcome != controller.OutcomeStarted ||
		p.Events[1].Kind != controller.KindCoding || p.Events[1].Agent != "cursor" {
		t.Fatalf("second page = %+v", p)
	}
	p, _ = d.EventHistory(HistoryQuery{Limit: 10, Calls: true})
	if len(p.Events) != 1 || p.Events[0].Call == nil || p.Events[0].Agent != "codex" {
		t.Fatalf("calls = %+v", p)
	}
	p, _ = d.EventHistory(HistoryQuery{Limit: 10})
	if len(p.Events) != 6 { // every event but the call, the daemon's own included
		t.Fatalf("everything = %d events", len(p.Events))
	}
}

func TestPageOf_Memory_NewestFirstAndBounded(t *testing.T) {
	t.Parallel()
	t0 := time.Unix(1_800_000_000, 0)
	var es []controller.Event
	for i, p := range []string{"shop", "shop.x", "shopper", "", "shop"} {
		es = append(es, controller.Event{Time: t0.Add(time.Duration(i) * time.Second), Project: p, Message: "x"})
	}
	tests := []struct {
		name     string
		q        HistoryQuery
		want     []int // seconds after t0
		wantMore bool
	}{
		{"a project and its worktrees", HistoryQuery{Project: "shop", Limit: 10}, []int{4, 1, 0}, false},
		{"one worktree", HistoryQuery{Project: "shop.x", Limit: 10}, []int{1}, false},
		{"limited", HistoryQuery{Limit: 2}, []int{4, 3}, true},
		{"between", HistoryQuery{Limit: 10, Before: t0.Add(4 * time.Second), After: t0.Add(time.Second)}, []int{3, 2}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := PageOf(es, tt.q)
			var got []int
			for _, e := range p.Events {
				got = append(got, int(e.Time.Sub(t0)/time.Second))
			}
			if len(got) != len(tt.want) || p.More != tt.wantMore {
				t.Fatalf("got %v more %v, want %v more %v", got, p.More, tt.want, tt.wantMore)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestHistoryRoutes_BadQuery_BadRequest(t *testing.T) {
	d := testDaemon(t)
	mux := http.NewServeMux()
	d.snap = NewSnapshot(d, 0)
	historyRoutes(mux, d)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	for _, q := range []string{"limit=0", "limit=x", "before=yesterday"} {
		resp, err := http.Get(ts.URL + "/v1/events/history?" + q)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %s", q, resp.Status)
		}
	}
	resp, err := http.Get(ts.URL + "/v1/coding/calls?project=shop")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var p EventPage
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil || p.Events == nil {
		t.Fatalf("calls = %+v, %v", p, err)
	}
}
