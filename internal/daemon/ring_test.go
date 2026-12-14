package daemon

import (
	"slices"
	"testing"
)

func TestRing_Push_KeepsNewestOldestFirst(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		capacity int
		push     []int
		want     []int
		last     int
		hasLast  bool
	}{
		{name: "empty", capacity: 3, want: []int{}},
		{name: "partly full", capacity: 3, push: []int{1, 2}, want: []int{1, 2}, last: 2, hasLast: true},
		{name: "exactly full", capacity: 3, push: []int{1, 2, 3}, want: []int{1, 2, 3}, last: 3, hasLast: true},
		{name: "wrapped", capacity: 3, push: []int{1, 2, 3, 4, 5}, want: []int{3, 4, 5}, last: 5, hasLast: true},
		{name: "wrapped twice", capacity: 2, push: []int{1, 2, 3, 4, 5, 6, 7}, want: []int{6, 7}, last: 7, hasLast: true},
		{name: "zero capacity keeps one", capacity: 0, push: []int{1, 2}, want: []int{2}, last: 2, hasLast: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRing[int](tt.capacity)
			for _, v := range tt.push {
				r.push(v)
			}
			if got := r.items(); !slices.Equal(got, tt.want) {
				t.Errorf("items %v, want %v", got, tt.want)
			}
			last, ok := r.last()
			if ok != tt.hasLast || last != tt.last {
				t.Errorf("last %d %v, want %d %v", last, ok, tt.last, tt.hasLast)
			}
		})
	}
}

func TestRing_Items_IsACopy(t *testing.T) {
	t.Parallel()
	r := newRing[int](2)
	r.push(1)
	got := r.items()
	got[0] = 99
	if r.items()[0] != 1 {
		t.Error("changing items changed the ring")
	}
}
