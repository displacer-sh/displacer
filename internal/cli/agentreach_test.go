package cli

import (
	"net/netip"
	"slices"
	"testing"
)

func TestReachAddrs_Table_ListsWhereLaptopsDial(t *testing.T) {
	ip := netip.MustParseAddr
	ifaces := []ifaceAddr{
		{"lo0", ip("127.0.0.1")},
		{"en0", ip("fe80::1")},
		{"en0", ip("fd23::5")},
		{"en0", ip("192.168.5.1")},
		{"docker0", ip("172.17.0.1")},
		{"br-1a2b", ip("172.18.0.1")},
		{"veth9", ip("10.0.0.9")},
		{"en1", ip("10.1.2.3")},
	}
	tests := []struct {
		name      string
		listen    string
		advertise []string
		names     []string
		want      []string
	}{
		{"listens nowhere", "", nil, []string{"studio.local"}, nil},
		{"none", "none", []string{"studio.local"}, nil, nil},
		{"all interfaces, IPv4 first", ":7443", nil, nil,
			[]string{"192.168.5.1:7443", "10.1.2.3:7443", "[fd23::5]:7443"}},
		{"unspecified host", "0.0.0.0:7443", nil, nil,
			[]string{"192.168.5.1:7443", "10.1.2.3:7443", "[fd23::5]:7443"}},
		{"one host", "192.168.5.1:9000", nil, nil, []string{"192.168.5.1:9000"}},
		{"advertised, port filled in", ":7443", []string{"studio.local", "192.168.5.1:8443", "fd00::1", "studio.local"}, nil,
			[]string{"studio.local:7443", "192.168.5.1:8443", "[fd00::1]:7443"}},
		{"names it was reached by first", ":7443", nil, []string{"studio.local", "box.example.com"},
			[]string{"studio.local:7443", "box.example.com:7443", "192.168.5.1:7443", "10.1.2.3:7443", "[fd23::5]:7443"}},
		{"names before its one host", "192.168.5.1:9000", nil, []string{"studio.local"},
			[]string{"studio.local:9000", "192.168.5.1:9000"}},
		{"advertised wins over names", ":7443", []string{"vm.example.com"}, []string{"studio.local"},
			[]string{"vm.example.com:7443"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := reachAddrs(tt.listen, tt.advertise, tt.names, ifaces); !slices.Equal(got, tt.want) {
				t.Errorf("reachAddrs = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReachAddrs_ManyInterfaces_Capped(t *testing.T) {
	var ifaces []ifaceAddr
	for i := range 10 {
		ifaces = append(ifaces, ifaceAddr{"en0", netip.AddrFrom4([4]byte{10, 0, 0, byte(i + 1)})})
	}
	if got := reachAddrs(":7443", nil, nil, ifaces); len(got) != maxReach {
		t.Errorf("got %d addresses, want %d", len(got), maxReach)
	}
}
