package daemon

import (
	"slices"
	"testing"

	"displacer.sh/displacer/internal/mesh"
)

func TestMovedTo_Table_SavesOnlyOverAStaleIP(t *testing.T) {
	direct := func(dialed string) mesh.LinkInfo {
		return mesh.LinkInfo{Name: "studio", Path: mesh.PathDirect, Connected: true, Dialed: dialed}
	}
	tests := []struct {
		name  string
		saved string
		link  mesh.LinkInfo
		want  string
	}{
		{"new IP", "192.168.5.0:7443", direct("192.168.5.1:7443"), "192.168.5.1:7443"},
		{"IP to a name it reported", "192.168.5.0:7443", direct("studio.local:7443"), "studio.local:7443"},
		{"IPv6", "[fd00::1]:7443", direct("[fd00::2]:7443"), "[fd00::2]:7443"},
		{"saved one works", "192.168.5.1:7443", direct("192.168.5.1:7443"), ""},
		{"a name stays", "studio.local:7443", direct("192.168.5.1:7443"), ""},
		{"relayed", "192.168.5.0:7443", mesh.LinkInfo{Path: mesh.PathRelay, Connected: true}, ""},
		{"hole-punched", "192.168.5.0:7443", mesh.LinkInfo{Path: mesh.PathP2P, Connected: true}, ""},
		{"down", "192.168.5.0:7443", mesh.LinkInfo{}, ""},
		{"through the hub", "", direct("192.168.5.1:7443"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := movedTo(tt.saved, tt.link); got != tt.want {
				t.Errorf("movedTo(%q) = %q, want %q", tt.saved, got, tt.want)
			}
		})
	}
}

func TestReachBook_Addrs_SavedFirstThenReported(t *testing.T) {
	var b reachBook
	studio := server{Name: "studio", Addr: "192.168.5.0:7443"}
	if got := b.addrs(studio); !slices.Equal(got, []string{"192.168.5.0:7443"}) {
		t.Errorf("before any report: %q", got)
	}
	if !b.set("studio", []string{"192.168.5.1:7443", "192.168.5.0:7443"}) {
		t.Error("first report: set says unchanged")
	}
	if b.set("studio", []string{"192.168.5.1:7443", "192.168.5.0:7443"}) {
		t.Error("same report: set says changed")
	}
	if got, want := b.addrs(studio), []string{"192.168.5.0:7443", "192.168.5.1:7443"}; !slices.Equal(got, want) {
		t.Errorf("addrs = %q, want %q", got, want)
	}
	if got := b.addrs(server{Name: "do", Addr: "hub:do"}); got != nil {
		t.Errorf("hub machine: %q", got)
	}
}

func TestAddrWhy_Table_WarnsOnlyForAnUnlistedIP(t *testing.T) {
	direct := func(dialed string) mesh.LinkInfo {
		return mesh.LinkInfo{Path: mesh.PathDirect, Dialed: dialed}
	}
	reach := []string{"10.0.0.5:7443"}
	tests := []struct {
		name  string
		l     mesh.LinkInfo
		reach []string
		warn  bool
	}{
		{"listed", direct("10.0.0.5:7443"), reach, false},
		{"unlisted IP", direct("192.168.5.1:7443"), reach, true},
		{"unlisted name", direct("studio.local:7443"), reach, false},
		{"older agent reports nothing", direct("192.168.5.1:7443"), nil, false},
		{"relayed", mesh.LinkInfo{Path: mesh.PathRelay, Dialed: "192.168.5.1:7443"}, reach, false},
		{"not dialed", direct(""), reach, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			why, fix := addrWhy("studio", tt.l, tt.reach)
			if (why != "") != tt.warn || (fix != "") != tt.warn {
				t.Errorf("addrWhy = %q, %q; want a warning: %v", why, fix, tt.warn)
			}
		})
	}
}
