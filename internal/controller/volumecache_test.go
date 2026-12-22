package controller

import (
	"reflect"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

func TestSkipCaches_Cases_LeavesCachesBehind(t *testing.T) {
	const (
		cache = "dx_p_gocache"
		data  = "dx_p_data"
	)
	full := func(name string) wire.VolumeState { return wire.VolumeState{Name: name, Exists: true, Size: 10} }
	none := func(name string) wire.VolumeState { return wire.VolumeState{Name: name} }
	both := []wire.VolumeState{full(cache), full(data)}
	tests := []struct {
		name         string
		platform     string
		srcArch      string
		dstArch      string
		src, dst     []wire.VolumeState
		want         []string
		wantNoteWith string
	}{
		{"same arch, target has none: copied", "", "arm64", "arm64", both, []wire.VolumeState{none(cache), none(data)}, []string{cache, data}, ""},
		{"arm64 to amd64: cache stays", "", "arm64", "amd64", both, []wire.VolumeState{none(cache), none(data)}, []string{data}, "arm64"},
		{"an older node says no arch: copied", "", "arm64", "", both, []wire.VolumeState{none(cache), none(data)}, []string{cache, data}, ""},
		{"a platform runs one arch everywhere: copied", "linux/amd64", "arm64", "amd64", both, []wire.VolumeState{none(cache), none(data)}, []string{cache, data}, ""},
		{"target has its own cache: kept", "", "arm64", "arm64", both, []wire.VolumeState{full(cache), none(data)}, []string{data}, "its own from before"},
		{"empty cache: nothing to say", "", "arm64", "amd64", []wire.VolumeState{{Name: cache, Exists: true, Empty: true}, full(data)}, nil, []string{cache, data}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &compose.Service{Name: "check", Volumes: []compose.Volume{
				{Source: "gocache", Target: "/cache", Cache: true},
				{Source: "data", Target: "/data"},
			}}
			if tt.platform != "" {
				svc.Run = &wire.RunOptions{Platform: tt.platform}
			}
			c := &Controller{id: "p", proj: &compose.Project{Services: map[string]*compose.Service{"check": svc}}}
			src := wire.VolumesInfo{Arch: tt.srcArch, Volumes: tt.src}
			dst := wire.VolumesInfo{Arch: tt.dstArch, Volumes: tt.dst}
			got, notes := c.skipCaches("check", "laptop", "box", src, dst, nil)
			var names []string
			for _, v := range got.Volumes {
				names = append(names, v.Name)
			}
			if !reflect.DeepEqual(names, tt.want) {
				t.Errorf("kept %v; want %v", names, tt.want)
			}
			if tt.wantNoteWith == "" && len(notes) > 0 {
				t.Errorf("notes %q; want none", notes)
			}
			if tt.wantNoteWith != "" && (len(notes) != 1 || !strings.Contains(notes[0], tt.wantNoteWith)) {
				t.Errorf("notes %q; want one with %q", notes, tt.wantNoteWith)
			}
		})
	}
}
