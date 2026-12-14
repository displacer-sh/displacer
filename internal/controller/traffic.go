package controller

import (
	"context"
	"errors"
	"sort"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// Traffic is what the instance's proxies carried, summed over every node it
// uses: totals since each node started, per calling and called service.
// Only calls that cross machines go through a proxy, so calls between
// services on the same machine aren't counted. A node that can't answer is
// left out; its error is returned with what the others said.
func (c *Controller) Traffic(ctx context.Context) ([]wire.Traffic, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var per [][]wire.Traffic
	var errs []error
	for _, n := range sortedKeys(c.usedNodes()) {
		ts, err := c.nodeFor(n).Traffic(ctx, c.id)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		per = append(per, ts)
	}
	return mergeTraffic(per), errors.Join(errs...)
}

// mergeTraffic adds up each source → target pair across nodes. Two nodes
// can both carry a pair when a calling service has a copy on each (an
// overlay's base services, say).
func mergeTraffic(per [][]wire.Traffic) []wire.Traffic {
	type key struct{ source, target string }
	sum := map[key]*wire.Traffic{}
	for _, ts := range per {
		for _, t := range ts {
			k := key{t.Source, t.Target}
			s := sum[k]
			if s == nil {
				s = &wire.Traffic{Source: t.Source, Target: t.Target}
				sum[k] = s
			}
			s.Conns += t.Conns
			s.Active += t.Active
			s.BytesOut += t.BytesOut
			s.BytesIn += t.BytesIn
		}
	}
	out := make([]wire.Traffic, 0, len(sum))
	for _, s := range sum {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Target < out[j].Target
	})
	return out
}
