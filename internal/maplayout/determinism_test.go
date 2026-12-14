package maplayout

import "testing"

func TestLayout_ShuffledInput_ByteIdenticalJSON(t *testing.T) {
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			want := mustJSON(t, Layout(sc.in, Options{}))
			for seed := range uint64(4) {
				if got := mustJSON(t, Layout(shuffled(sc.in, seed+1), Options{})); got != want {
					t.Fatalf("seed %d: JSON differs from unshuffled input", seed+1)
				}
			}
		})
	}
}

func TestLayout_RepeatedCalls_SameJSON(t *testing.T) {
	in := scenarioMany()
	a, b := mustJSON(t, Layout(in, Options{})), mustJSON(t, Layout(in, Options{}))
	if a != b {
		t.Fatal("two calls differ")
	}
}

func TestLayout_ExtraRoute_BandsUnchanged(t *testing.T) {
	in := scenarioMany()
	before := Layout(in, Options{})
	in.Routes = append(in.Routes, r("web.main", "files.main"))
	after := Layout(in, Options{})
	if mustJSONBands(t, before) != mustJSONBands(t, after) {
		t.Fatal("adding a route moved a band")
	}
}

func mustJSONBands(t *testing.T, r Result) string {
	t.Helper()
	return mustJSON(t, Result{Bands: r.Bands, Hub: r.Hub})
}
