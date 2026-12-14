package daemon

import (
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestInstTraffic_Add_RatesFromTotals(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	tr := func(conns, out, in uint64, active int64) []wire.Traffic {
		return []wire.Traffic{{Source: "api", Target: "db", Conns: conns, BytesOut: out, BytesIn: in, Active: active}}
	}
	type round struct {
		after time.Duration
		cur   []wire.Traffic
	}
	tests := []struct {
		name      string
		rounds    []round
		wantN     int     // samples for api → db
		wantConns float64 // in the last sample
		wantBytes float64
	}{
		{name: "first round is the baseline", rounds: []round{{0, tr(10, 100, 1000, 1)}}, wantN: 0},
		{name: "rate over the interval", rounds: []round{{0, tr(10, 100, 1000, 1)}, {2 * time.Second, tr(14, 300, 3000, 2)}},
			wantN: 1, wantConns: 2, wantBytes: 1100},
		{name: "idle pair records zero", rounds: []round{{0, tr(10, 100, 1000, 0)}, {2 * time.Second, tr(10, 100, 1000, 0)}},
			wantN: 1},
		{name: "a node restart gives no rate", rounds: []round{{0, tr(10, 100, 1000, 0)}, {2 * time.Second, tr(1, 10, 10, 0)}},
			wantN: 1},
		{name: "after a restart rates resume", rounds: []round{{0, tr(10, 100, 1000, 0)}, {2 * time.Second, tr(1, 10, 10, 0)}, {4 * time.Second, tr(3, 30, 30, 0)}},
			wantN: 2, wantConns: 1, wantBytes: 20},
		{name: "new pair counts all of it", rounds: []round{{0, nil}, {2 * time.Second, tr(4, 1000, 1000, 0)}},
			wantN: 1, wantConns: 2, wantBytes: 1000},
		{name: "a missed round keeps the totals", rounds: []round{{0, tr(10, 0, 0, 0)}, {2 * time.Second, nil}, {4 * time.Second, tr(18, 0, 0, 0)}},
			wantN: 1, wantConns: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := newInstTraffic(10)
			for _, r := range tt.rounds {
				it.add(t0.Add(r.after), r.cur)
			}
			es := it.series()
			var samples []EdgeSample
			for _, e := range es {
				if e.Source == "api" && e.Target == "db" {
					samples = e.Samples
				}
			}
			if len(samples) != tt.wantN {
				t.Fatalf("samples %+v, want %d", samples, tt.wantN)
			}
			if tt.wantN == 0 {
				return
			}
			s := samples[len(samples)-1]
			if s.Conns != tt.wantConns || s.Bytes != tt.wantBytes {
				t.Errorf("last sample %+v, want conns %v bytes %v", s, tt.wantConns, tt.wantBytes)
			}
		})
	}
}

func TestInstTraffic_Series_SortedWithTotals(t *testing.T) {
	t.Parallel()
	it := newInstTraffic(5)
	it.add(time.Now(), []wire.Traffic{{Source: "web", Target: "api", Conns: 1}, {Source: "api", Target: "db", Conns: 2}, {Source: "api", Target: "cache", Conns: 3}})
	es := it.series()
	var got []string
	for _, e := range es {
		got = append(got, e.Source+">"+e.Target)
	}
	want := []string{"api>cache", "api>db", "web>api"}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("order %v, want %v", got, want)
	}
	if es[1].Total.Conns != 2 || es[1].Samples == nil {
		t.Errorf("api>db %+v", es[1])
	}
}

func TestRatesOver_Samples_AverageOverWindow(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	at := func(ago time.Duration, conns, bytes float64) EdgeSample {
		return EdgeSample{Time: now.Add(-ago), Conns: conns, Bytes: bytes}
	}
	tests := []struct {
		name    string
		samples []EdgeSample
		want    Rate
		absent  bool
	}{
		{name: "no samples", absent: true},
		{name: "all too old", samples: []EdgeSample{at(30*time.Second, 9, 9)}, absent: true},
		{name: "one", samples: []EdgeSample{at(time.Second, 4, 100)}, want: Rate{RPS: 4, BPS: 100}},
		{name: "old ones ignored, the rest averaged",
			samples: []EdgeSample{at(20*time.Second, 100, 100), at(6*time.Second, 2, 1000), at(4*time.Second, 4, 0), at(2*time.Second, 0, 2000)},
			want:    Rate{RPS: 2, BPS: 1000}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ratesOver([]EdgeSeries{{Source: "api", Target: "db", Samples: tt.samples}}, now, 10*time.Second)
			r, ok := got[[2]string{"api", "db"}]
			if ok == tt.absent || r != tt.want {
				t.Errorf("got %+v %v, want %+v (absent %v)", r, ok, tt.want, tt.absent)
			}
		})
	}
}
