package daemon

import (
	"encoding/json"
	"net/http"
	"time"

	"displacer.sh/displacer/internal/controller"
)

// The app's own routes, under /app/v1: what the menu bar panel and the
// app's window read and nothing else does. They change with the app, which
// ships its own displacer, so they make no promise to anyone else; the
// public, versioned API is /v1.

// Message types on /app/v1/stream.
const (
	StreamEvent    = "event"    // a daemon event, in Event
	StreamSnapshot = "snapshot" // a read of the snapshot: Changed instances (maybe none), AsOf
	StreamStats    = "stats"    // new machine and traffic samples: re-read /v1/stats
	StreamPing     = "ping"     // nothing new; keeps the stream's reader awake
)

// StreamMessage is one line of /app/v1/stream.
type StreamMessage struct {
	Type    string            `json:"type"`
	Event   *controller.Event `json:"event,omitempty"`
	Changed []string          `json:"changed,omitempty"`
	AsOf    time.Time         `json:"asOf,omitzero"`
	Seq     uint64            `json:"seq,omitempty"`
}

// Statuses is /app/v1/statuses's answer.
type Statuses struct {
	Statuses map[string]controller.Status `json:"statuses"`
	AsOf     time.Time                    `json:"asOf,omitzero"`
}

// streamPing and streamStatsPoll pace the stream: how often an idle one
// sends a ping, and how often it looks for new samples.
const (
	streamPing      = 25 * time.Second
	streamStatsPoll = time.Second
)

// appRoutes registers the app's own routes: what needs attention, the
// overall live state, every instance's status from the snapshot by
// instance ID (an instance whose last read failed is left out), and the
// stream.
func appRoutes(mux *http.ServeMux, b Backend) {
	get(mux, "/app/v1/attention", func(*http.Request) (any, error) {
		return Attention(b.Info(), b.Snapshot().Statuses(), b.Stats().Last(1)), nil
	})
	get(mux, "/app/v1/live", func(*http.Request) (any, error) {
		in, snap := b.Info(), b.Snapshot()
		statuses := snap.Statuses()
		return LiveOf(in, statuses, Attention(in, statuses, b.Stats().Last(1)), snap.AsOf()), nil
	})
	get(mux, "/app/v1/statuses", func(*http.Request) (any, error) {
		snap := b.Snapshot()
		return Statuses{Statuses: snap.Statuses(), AsOf: snap.AsOf()}, nil
	})
	mux.HandleFunc("GET /app/v1/stream", func(w http.ResponseWriter, r *http.Request) { stream(w, r, b) })
	// ?app= is the app's version; ?check=1 reads the channel now.
	get(mux, "/app/v1/update", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		return b.AppUpdate(r.Context(), q.Get("app"), q.Get("check") == "1"), nil
	})
}

// stream sends newline-delimited StreamMessages until the client goes
// away: every daemon event, a notice after each read of the snapshot, and
// a notice when there are new stats. Clients re-read what a notice names
// rather than rebuild state from events, so they can't drift.
func stream(w http.ResponseWriter, r *http.Request, b Backend) {
	events, unsubscribe := b.Subscribe("")
	defer unsubscribe()
	notices, unwatch := b.Snapshot().Watch()
	defer unwatch()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	send := func(m StreamMessage) bool {
		if enc.Encode(m) != nil {
			return false
		}
		if fl != nil {
			fl.Flush()
		}
		return true
	}
	seq := b.Stats().Seq
	if !send(StreamMessage{Type: StreamSnapshot, AsOf: b.Snapshot().AsOf()}) {
		return
	}
	ping := time.NewTicker(streamPing)
	defer ping.Stop()
	poll := time.NewTicker(streamStatsPoll)
	defer poll.Stop()
	for {
		var m StreamMessage
		select {
		case e, ok := <-events:
			if !ok {
				return
			}
			m = StreamMessage{Type: StreamEvent, Event: &e}
		case n := <-notices:
			m = StreamMessage{Type: StreamSnapshot, Changed: n.Changed, AsOf: n.AsOf}
		case <-poll.C:
			s := b.Stats().Seq
			if s == seq {
				continue
			}
			seq = s
			m = StreamMessage{Type: StreamStats, Seq: s}
		case <-ping.C:
			m = StreamMessage{Type: StreamPing}
		case <-r.Context().Done():
			return
		}
		if !send(m) {
			return
		}
	}
}
