package daemon

import (
	"slices"
	"testing"
)

func TestNodeNames_Next_RenameAtStartup(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		saved      nodeNames
		cur        string
		wantWas    string
		wantFormer []string
	}{
		{name: "first start records the name", cur: "studio"},
		{name: "same name changes nothing", saved: nodeNames{Name: "studio", Former: []string{"air"}}, cur: "studio", wantFormer: []string{"air"}},
		{name: "a new name takes over the old one", saved: nodeNames{Name: "air"}, cur: "studio", wantWas: "air", wantFormer: []string{"air"}},
		{name: "the newest former name comes first", saved: nodeNames{Name: "studio", Former: []string{"air"}}, cur: "mini", wantWas: "studio", wantFormer: []string{"studio", "air"}},
		{name: "a name back again leaves the former", saved: nodeNames{Name: "studio", Former: []string{"air"}}, cur: "air", wantWas: "studio", wantFormer: []string{"studio"}},
		{
			name: "at most maxFormer are kept", saved: nodeNames{Name: "a", Former: []string{"b", "c", "d", "e", "f", "g", "h", "i"}},
			cur: "z", wantWas: "a", wantFormer: []string{"a", "b", "c", "d", "e", "f", "g", "h"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, was := tt.saved.next(tt.cur)
			if got.Name != tt.cur || was != tt.wantWas || !slices.Equal(got.Former, tt.wantFormer) {
				t.Errorf("next(%q) = %+v, %q; want former %v, was %q", tt.cur, got, was, tt.wantFormer, tt.wantWas)
			}
		})
	}
}
