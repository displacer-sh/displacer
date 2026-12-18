package dockerapi

import (
	"slices"
	"testing"
)

func TestExposedTCP_Ports_SingleTCPSorted(t *testing.T) {
	tests := []struct {
		name    string
		exposed map[string]struct{}
		want    []int
	}{
		{"none", nil, nil},
		{"tcp", map[string]struct{}{"5432/tcp": {}}, []int{5432}},
		{"no protocol is tcp", map[string]struct{}{"6379": {}}, []int{6379}},
		{"sorted", map[string]struct{}{"9000/tcp": {}, "80/tcp": {}}, []int{80, 9000}},
		{"udp left out", map[string]struct{}{"53/udp": {}, "53/tcp": {}}, []int{53}},
		{"ranges and junk left out", map[string]struct{}{"8000-8010/tcp": {}, "x/tcp": {}, "0/tcp": {}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := exposedTCP(tt.exposed); !slices.Equal(got, tt.want) {
				t.Errorf("exposedTCP = %v, want %v", got, tt.want)
			}
		})
	}
}
