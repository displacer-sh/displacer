package daemon

import (
	"slices"
	"sort"
	"strings"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// pair is a caller and the service it called.
type pair struct{ source, target string }

// instTraffic turns an instance's running totals into rates per pair.
type instTraffic struct {
	size   int
	lastAt time.Time // the last round; zero before the first
	prev   map[pair]stamped
	rings  map[pair]*ring[EdgeSample]
}

// stamped is a pair's totals and when they were read.
type stamped struct {
	wire.Traffic
	at time.Time
}

// newInstTraffic keeps size samples per pair.
func newInstTraffic(size int) *instTraffic {
	return &instTraffic{size: size, prev: map[pair]stamped{}, rings: map[pair]*ring[EdgeSample]{}}
}

// add records one round of totals. The first round only sets the baseline.
// A total that went down (a node restarted) gives that round no rate rather
// than a made-up one. A pair missing from a round keeps its history, so a
// node that missed one round doesn't erase it. A pair new since the last
// round started from nothing then.
func (t *instTraffic) add(now time.Time, cur []wire.Traffic) {
	first := t.lastAt.IsZero()
	for _, c := range cur {
		k := pair{c.Source, c.Target}
		p, seen := t.prev[k]
		if !seen {
			p = stamped{wire.Traffic{Source: c.Source, Target: c.Target}, t.lastAt}
		}
		t.prev[k] = stamped{c, now}
		if first {
			continue
		}
		r := t.rings[k]
		if r == nil {
			r = newRing[EdgeSample](t.size)
			t.rings[k] = r
		}
		r.push(rate(p, c, now))
	}
	t.lastAt = now
}

// rate is a pair's sample from its previous totals p to c.
func rate(p stamped, c wire.Traffic, now time.Time) EdgeSample {
	s := EdgeSample{Time: now, Active: c.Active}
	dt := now.Sub(p.at).Seconds()
	if dt <= 0 || c.Conns < p.Conns || c.BytesIn < p.BytesIn || c.BytesOut < p.BytesOut {
		return s
	}
	s.Conns = float64(c.Conns-p.Conns) / dt
	s.Bytes = float64(c.BytesIn-p.BytesIn+c.BytesOut-p.BytesOut) / dt
	return s
}

// series is every pair, by source then target.
func (t *instTraffic) series() []EdgeSeries {
	out := make([]EdgeSeries, 0, len(t.prev))
	for k, tot := range t.prev {
		e := EdgeSeries{Source: k.source, Target: k.target, Total: tot.Traffic, Samples: []EdgeSample{}}
		if r := t.rings[k]; r != nil {
			e.Samples = r.items()
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Target < out[j].Target
	})
	return out
}

// sortTail sorts all but the first name: this machine stays first.
func sortTail(names []string) {
	if len(names) > 1 {
		slices.SortFunc(names[1:], strings.Compare)
	}
}
