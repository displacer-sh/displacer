package maplayout

import "testing"

// teamHubInput is a team's hub map: five machines, four laptops placed
// after them, direct and p2p links, and two relayed ones. Laid out again
// with each machine a ring larger (as the web hub does), one laptop
// stands right beside the hub, with its label between them.
func teamHubInput() Input {
	var in Input
	for _, m := range []string{"devbox", "hetzner-1", "do", "aws-gpu-1", "aws-build"} {
		in.Hosts = append(in.Hosts, Host{ID: m, Name: m, Kind: KindServer, Online: true})
	}
	for _, m := range []string{"alice-laptop", "bob-laptop", "mel-laptop", "raj-laptop"} {
		in.Hosts = append(in.Hosts, Host{ID: m, Name: m, Kind: KindTeam, Online: true})
	}
	in.Hub = &Hub{ID: "hub"}
	in.Links = []Link{
		{A: "alice-laptop", B: "devbox", Kind: LinkDirect}, {A: "bob-laptop", B: "hetzner-1", Kind: LinkDirect},
		{A: "aws-build", B: "aws-gpu-1", Kind: LinkDirect}, {A: "alice-laptop", B: "aws-gpu-1", Kind: LinkP2P},
		{A: "mel-laptop", B: "hetzner-1", Kind: LinkP2P}, {A: "raj-laptop", B: "do", Kind: LinkP2P},
		{A: "bob-laptop", B: "do", Kind: LinkP2P}, {A: "mel-laptop", B: "aws-gpu-1", Kind: LinkRelayed},
		{A: "raj-laptop", B: "devbox", Kind: LinkRelayed},
	}
	first := Layout(in, Options{})
	prev := &Placement{Hosts: map[string]HostPlace{}, Relayed: first.Placement.Relayed}
	for _, m := range []string{"devbox", "hetzner-1", "do", "aws-gpu-1", "aws-build"} {
		prev.Hosts[m] = HostPlace{Cell: -1, Rings: 1}
	}
	in.Previous = prev
	return in
}

func TestLayout_HostBesideHub_LegReachesHub(t *testing.T) {
	r := Layout(teamHubInput(), Options{})
	if len(r.Problems) > 0 {
		t.Fatalf("problems: %v", r.Problems)
	}
	for _, b := range r.Bands {
		if !b.ViaHub {
			continue
		}
		hubAt := -1
		for i, p := range b.Path {
			if dist(p, r.Hub.Centre) < 1e-6 {
				hubAt = i
			}
		}
		if hubAt <= 0 || hubAt >= len(b.Path)-1 {
			t.Errorf("%s doesn't pass through the hub's centre: %v", b.ID, b.Path)
		}
	}
}
