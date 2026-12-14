package demo

import (
	"slices"
	"time"

	"displacer.sh/displacer/internal/controller"
)

// Activity's history: the events the controller and the daemon would have
// written, in their own words, so the page reads sessions from them as it
// does from a real log. Times are before the demo started. "Now" is the
// demo clock's 14:20, and the person last looked at 13:10.

// ev is one event: when (day 0 is today, 1 yesterday, at a time on the
// demo's clock), the instance and the words.
type ev struct {
	day       int
	at        string // hh:mm:ss on the demo's clock
	inst, msg string
	state     string
}

// mockNow is the demo's clock at the demo's start.
const mockNow = "14:20:00"

// history is the events, grouped by session rather than in time order.
var history = []ev{
	// yesterday: the person moves queue and worker to edge-fra; cursor's own copy of web
	{1, "17:04:58", "shop", "queue is running on devbox", ""},
	{1, "17:04:59", "shop", "worker is running on devbox", ""},
	{1, "17:05:40", "shop", "queue: moving to edge-fra with its data: 1 volume(s), 84 MB; it pauses while they copy", ""},
	{1, "17:06:04", "shop", "queue: moved with 84 MB of data; paused 19.2s", ""},
	{1, "17:08:52", "shop", "worker: moving to edge-fra", ""},
	{1, "17:09:09", "shop", "worker: now on edge-fra (16.9s)", ""},
	{1, "16:10:22", "shop.fix-cart-total", "coding agent cursor connected", ""},
	{1, "16:10:30", "shop.fix-cart-total", "web: needed for edit", ""},
	{1, "16:10:31", "shop.fix-cart-total", "web: forking onto laptop", ""},
	{1, "16:10:50", "shop.fix-cart-total", "web: forked on laptop (19.4s)", ""},
	{1, "16:51:40", "shop.fix-cart-total", "web: redeploying on laptop", ""},
	{1, "16:51:53", "shop.fix-cart-total", "web: now on laptop (13.2s)", ""},
	{1, "16:52:10", "shop.fix-cart-total", "coding agent cursor disconnected", ""},

	// today
	{0, "10:05:12", "shop.chore-deps-bump", "coding agent copilot connected", ""},
	{0, "10:05:14", "shop.chore-deps-bump", "sync: forking [], redeploying [api web]", ""},
	{0, "10:05:15", "shop.chore-deps-bump", "web: redeploying on laptop", ""},
	{0, "10:05:32", "shop.chore-deps-bump", "web: now on laptop (17.0s)", ""},
	{0, "10:05:33", "shop.chore-deps-bump", "api: redeploying on devbox", ""},
	{0, "10:05:54", "shop.chore-deps-bump", "api: now on devbox (21.2s)", ""},
	{0, "10:05:55", "shop.chore-deps-bump", "sync: done in 38.2s", ""},
	{0, "10:41:30", "shop.chore-deps-bump", "web: unforked; using the base's", ""},
	{0, "10:41:52", "shop.chore-deps-bump", "api: unforked; using the base's", ""},
	{0, "10:42:05", "shop.chore-deps-bump", "coding agent copilot disconnected", ""},

	{0, "11:40:08", "shop.feat-billing", "coding agent claude-code connected", ""},
	{0, "11:40:51", "shop.feat-billing", "sync: forking [api db], redeploying []", ""},
	{0, "11:40:52", "shop.feat-billing", "db: forking onto devbox", ""},
	{0, "11:41:07", "shop.feat-billing", "db: forked on devbox (15.1s)", ""},
	{0, "11:41:08", "shop.feat-billing", "api: forking onto laptop", ""},
	{0, "11:41:34", "shop.feat-billing", "api: forked on laptop (26.7s)", ""},
	{0, "11:41:35", "shop.feat-billing", "sync: done in 41.8s", ""},
	{0, "12:31:02", "shop.feat-billing", "coding agent claude-code disconnected", ""},

	{0, "12:47:33", "shop", "mail: redeploying on laptop", ""},
	{0, "12:47:36", "shop", "mail: now on laptop (3.4s)", ""},

	{0, "13:12:20", "shop.fix-login", "coding agent codex-mcp-client connected", ""},
	{0, "13:12:58", "shop.fix-login", "search: needed for loadtest", ""},
	{0, "13:12:59", "shop.fix-login", "search: forking onto devbox", ""},
	{0, "13:13:25", "shop.fix-login", "search: forked on devbox (26.3s)", ""},
	{0, "13:39:12", "shop.fix-login", "search: done (loadtest)", ""},
	{0, "13:39:14", "shop.fix-login", "search: unforked; using the base's", ""},
	{0, "13:39:40", "shop.fix-login", "coding agent codex-mcp-client disconnected", ""},

	{0, "13:24:02", "shop.feat-invoices-pdf", "coding agent gemini-cli connected", ""},
	{0, "13:24:40", "shop.feat-invoices-pdf", "pdf: needed for edit", ""},
	{0, "13:24:41", "shop.feat-invoices-pdf", "building pdf on laptop", ""},
	{0, "13:25:01", "shop.feat-invoices-pdf", "pdf is running on laptop", ""},
	{0, "14:18:20", "shop.feat-invoices-pdf", "pdf: moving to edge-fra", ""},
	{0, "14:18:58", "shop.feat-invoices-pdf", "pdf: now on edge-fra (38.6s)", ""},
	{0, "14:19:10", "shop.feat-invoices-pdf", "coding agent gemini-cli disconnected", ""},

	{0, "13:31:05", "shop.feat-billing", "coding agent claude-code connected", ""},
	{0, "13:51:14", "shop.feat-billing", "api: redeploying on laptop", ""},
	{0, "13:51:15", "shop.feat-billing", "building api on laptop", ""},
	{0, "13:51:48", "shop.feat-billing", "api: failed: exited 1 · 4 restarts: panic: billing: STRIPE_WEBHOOK_SECRET is not set", ""},
	{0, "13:52:01", "shop.feat-billing", "coding agent claude-code disconnected", ""},

	{0, "13:58:12", "shop.fix-cart-total", "coding agent cursor connected", ""},
	{0, "13:58:40", "shop.fix-cart-total", "db: forking onto devbox", ""},
	{0, "13:58:55", "shop.fix-cart-total", "db: forked on devbox (14.6s)", ""},
	{0, "14:19:38", "shop.fix-cart-total", "web: redeploying on laptop", ""},
	{0, "14:19:40", "shop.fix-cart-total", "building web on laptop", ""},

	// the other projects' work now (Overview's Working now)
	{0, "13:16:00", "atlas.fix-tiles", "coding agent codex-mcp-client connected", ""},
	{0, "13:20:10", "atlas.fix-tiles", "web: forking onto laptop", ""},
	{0, "13:20:31", "atlas.fix-tiles", "web: forked on laptop (21.0s)", ""},
	{0, "13:16:00", "ingest.feat-backfill", "coding agent claude-code connected", ""},
	{0, "13:18:40", "ingest.feat-backfill", "worker: forking onto hetzner-1", ""},
	{0, "13:19:02", "ingest.feat-backfill", "worker: forked on hetzner-1 (22.4s)", ""},
	{0, "14:08:00", "atlas.feat-rerank", "coding agent claude-code connected", ""},
	{0, "14:08:30", "atlas.feat-rerank", "qdrant is running on devbox", ""},
	{0, "14:08:31", "atlas.feat-rerank", "qdrant: moving to hetzner-1 with its data: 1 volume(s), 2.1 GB; it pauses while they copy", ""},
	{0, "14:13:00", "notes-api.feat-search", "coding agent copilot connected", ""},
	{0, "14:15:20", "notes-api.feat-search", "db: forking onto hetzner-1", ""},
	{0, "09:12:00", "ledger", "ledger is up on [hetzner-2]", controller.StateUp},
}

// History is the history, oldest first (Backend.EventHistory pages it).
func (d *Daemon) History() []controller.Event {
	now := clock(0, mockNow)
	out := make([]controller.Event, 0, len(history))
	for _, e := range history {
		out = append(out, controller.Event{Time: d.started.Add(clock(e.day, e.at) - now), Project: e.inst, Message: e.msg, State: e.state})
	}
	out = append(out, callEvents(func(day int, hms string) controller.Event {
		return controller.Event{Time: d.started.Add(clock(day, hms) - now)}
	})...)
	slices.SortStableFunc(out, func(a, b controller.Event) int { return a.Time.Compare(b.Time) })
	return out
}

// LastLooked is 13:10 on the demo's clock, for [Backend.Prefs].
func (d *Daemon) LastLooked() time.Time {
	return d.started.Add(clock(0, "13:10:00") - clock(0, mockNow))
}

// clock is a time on the demo's clock as a duration from the start of the
// day before yesterday. It panics on a malformed time, which can only be a
// typo in history.
func clock(day int, hms string) time.Duration {
	t, err := time.Parse("15:04:05", hms)
	if err != nil {
		panic("demo: bad clock " + hms)
	}
	return time.Duration(2-day)*24*time.Hour + time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute +
		time.Duration(t.Second())*time.Second
}
