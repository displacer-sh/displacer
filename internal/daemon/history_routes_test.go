package daemon_test

import (
	"net/url"
	"testing"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
)

// The demo's history is in words only, as an older log is: the route
// pages it structured, with the marks its agents and services show, and
// keeps the calls to their own route.
func TestRoutes_History_DemoWordsPagedStructured(t *testing.T) {
	ts := demoServer(t, "default")
	var p daemon.EventPage
	getJSON(t, ts.URL+"/v1/events/history?project=shop&limit=20", &p)
	if len(p.Events) != 20 || !p.More || p.Marks == nil {
		t.Fatalf("page: %d events, more %v, marks %v", len(p.Events), p.More, p.Marks)
	}
	kinds := map[string]int{}
	for i, e := range p.Events {
		if e.Call != nil {
			t.Fatalf("a call in history: %+v", e)
		}
		if i > 0 && e.Time.After(p.Events[i-1].Time) {
			t.Fatalf("event %d is newer than %d", i, i-1)
		}
		kinds[e.Kind]++
	}
	if kinds[controller.KindCoding] == 0 || kinds[controller.KindNote] == len(p.Events) {
		t.Errorf("kinds = %v", kinds)
	}
	if m, ok := p.Marks.Agents["claude-code"]; !ok || m.Slug != "claude" {
		t.Errorf("claude-code's mark = %+v", p.Marks.Agents)
	}

	oldest := p.Events[len(p.Events)-1].Time
	var next daemon.EventPage
	getJSON(t, ts.URL+"/v1/events/history?project=shop&limit=20&before="+url.QueryEscape(oldest.Format("2006-01-02T15:04:05.999999999Z07:00")), &next)
	if len(next.Events) == 0 || !next.Events[0].Time.Before(oldest) {
		t.Fatalf("next page = %+v", next.Events)
	}

	var calls daemon.EventPage
	getJSON(t, ts.URL+"/v1/coding/calls?project=shop.feat-billing", &calls)
	if len(calls.Events) != 8 {
		t.Fatalf("feat-billing's calls = %d", len(calls.Events))
	}
	for _, e := range calls.Events {
		if e.Call == nil || e.Kind != controller.KindCall {
			t.Fatalf("not a call: %+v", e)
		}
	}
}
