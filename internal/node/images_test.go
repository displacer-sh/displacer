package node

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestPickPrune_Budgets_PrunesPastAgeOrSize(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	imgs := []cachedImage{
		{Ref: "old:1", ID: "a", Size: 100, Used: ago(400)},
		{Ref: "old-running:1", ID: "b", Size: 100, Used: ago(400), InUse: true},
		{Ref: "mid:1", ID: "c", Size: 300, Used: ago(48)},
		{Ref: "new:1", ID: "d", Size: 300, Used: ago(1)},
		{Ref: "new-alias:1", ID: "d", Size: 300, Used: ago(2)},
		{Ref: "big-running:1", ID: "e", Size: 5000, Used: ago(500), InUse: true},
	}
	tests := []struct {
		name    string
		maxAge  time.Duration
		maxSize int64
		want    []string
	}{
		{"no limits", 0, 0, nil},
		{"age only: old and unused", 336 * time.Hour, 0, []string{"old:1"}},
		{"size only: least recently used first, shared IDs counted once", 0, 350,
			[]string{"old:1", "mid:1"}},
		{"size reached only once both tags of an ID go", 0, 50,
			[]string{"old:1", "mid:1", "new-alias:1", "new:1"}},
		{"both", 336 * time.Hour, 300, []string{"old:1", "mid:1"}},
		{"under budget", 0, 10_000, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := pickPrune(imgs, now, tt.maxAge, tt.maxSize)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("pickPrune = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTouchImage_Refs_BookOnlyWhatWarmingPulled(t *testing.T) {
	book := filepath.Join(t.TempDir(), "warmed.json")
	r := New(nil, "devbox", nil, Options{Images: ImageCache{Book: book}})
	r.touchImage("postgres:17", true)  // a warming pull
	r.touchImage("redis:7", false)     // already here, not ours
	r.touchImage("postgres:17", false) // run later

	fresh := New(nil, "devbox", nil, Options{Images: ImageCache{Book: book}}) // after a restart
	fresh.warm.mu.Lock()
	fresh.loadBook()
	got := fresh.warm.images
	fresh.warm.mu.Unlock()
	if len(got) != 1 || got["postgres:17"].Used.Before(got["postgres:17"].Pulled) {
		t.Errorf("book = %+v, want postgres:17 only, used after pulled", got)
	}
}
