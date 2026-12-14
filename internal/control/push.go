package control

import (
	"context"
	"slices"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// nodes is the TLS fingerprints of a team's current devices and machines.
func nodes(st *trust.State) []string {
	var out []string
	for _, d := range st.Devices() {
		if !d.Revoked {
			out = append(out, d.TLS)
		}
	}
	for _, m := range st.Machines() {
		out = append(out, m.TLS)
	}
	return out
}

// union returns the sorted fingerprints in a or b, each once.
func union(a, b []string) []string {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

// push sends r to each node in the background, on one goroutine the
// Server owns until Close. It's best effort: a node that isn't connected
// syncs when it next is.
func (s *Server) push(r trust.Record, targets []string) {
	if s.o.Push == nil || len(targets) == 0 {
		return
	}
	msg := wire.CtlRecords{Team: r.Team, Records: []trust.Record{r}}
	s.wg.Go(func() {
		for _, fp := range targets {
			if s.ctx.Err() != nil {
				return
			}
			ctx, cancel := context.WithTimeout(s.ctx, pushTimeout)
			err := s.o.Push(ctx, fp, wire.MCtlRecords, msg)
			cancel()
			if err != nil {
				s.o.Log.Debug("push records", "team", r.Team, "seq", r.Seq, "tls", short(fp), "err", err)
			}
		}
	})
}
