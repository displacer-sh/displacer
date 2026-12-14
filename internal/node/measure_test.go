package node

import (
	"context"
	"errors"
	"testing"

	"displacer.sh/displacer/internal/engine"
)

// measuring is an engine that can measure volumes; nothing else of it
// is used.
type measuring struct {
	engine.Engine
	n   int64
	err error
}

func (m measuring) VolumeMeasure(context.Context, string) (int64, error) { return m.n, m.err }

func TestMeasure_UnsizedVolume_MeasuredOrUnknown(t *testing.T) {
	full := engine.VolumeState{Exists: true}
	tests := []struct {
		name string
		eng  engine.Engine
		st   engine.VolumeState
		want int64
	}{
		{"measured", measuring{n: 839 << 20}, full, 839 << 20},
		{"measure fails", measuring{err: errors.New("no helper")}, full, -1},
		{"can't measure", struct{ engine.Engine }{}, full, -1},
		{"empty", measuring{n: 5}, engine.VolumeState{Exists: true, Empty: true}, 0},
		{"missing", measuring{n: 5}, engine.VolumeState{}, 0},
	}
	for _, tt := range tests {
		r := New(tt.eng, "devbox", nil, Options{})
		if got := r.measure(context.Background(), "v", tt.st); got != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, got, tt.want)
		}
	}
}
