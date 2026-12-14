package controller

import (
	"reflect"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

func TestMergeTraffic_PairsAcrossNodes_Summed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		per  [][]wire.Traffic
		want []wire.Traffic
	}{
		{name: "nothing", per: nil, want: []wire.Traffic{}},
		{name: "one node, sorted", per: [][]wire.Traffic{{
			{Source: "web", Target: "api", Conns: 1},
			{Source: "api", Target: "db", Conns: 2},
		}}, want: []wire.Traffic{
			{Source: "api", Target: "db", Conns: 2},
			{Source: "web", Target: "api", Conns: 1},
		}},
		{name: "same pair on two nodes adds up", per: [][]wire.Traffic{
			{{Source: "api", Target: "db", Conns: 2, Active: 1, BytesOut: 10, BytesIn: 100}},
			{{Source: "api", Target: "db", Conns: 3, Active: 0, BytesOut: 5, BytesIn: 50}},
		}, want: []wire.Traffic{{Source: "api", Target: "db", Conns: 5, Active: 1, BytesOut: 15, BytesIn: 150}}},
		{name: "unknown caller stays apart", per: [][]wire.Traffic{
			{{Source: "", Target: "db", Conns: 1}, {Source: "api", Target: "db", Conns: 1}},
		}, want: []wire.Traffic{{Source: "", Target: "db", Conns: 1}, {Source: "api", Target: "db", Conns: 1}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mergeTraffic(tt.per); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
