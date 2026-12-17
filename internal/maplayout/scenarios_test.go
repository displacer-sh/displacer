package maplayout

import "fmt"

// The Map mock's states, and scale cases, as inputs.

func c(service, wt, host string) Container {
	return Container{ID: service + "." + wt, Host: host, Worktree: wt, Service: service}
}

func r(from, to string) Route { return Route{From: from, To: to} }

var (
	hMac  = Host{ID: "mac", Name: "This Mac", Kind: KindThisMac, Online: true}
	hNas  = Host{ID: "nas", Name: "nas", Kind: KindServer, Online: true}
	hEdge = Host{ID: "edge", Name: "edge", Kind: KindServer, Online: true}
)

// mainRoutes are main's routes, client to server.
func mainRoutes(extra ...Route) []Route {
	rs := []Route{r("web.main", "api.main"), r("api.main", "db.main"), r("api.main", "cache.main"),
		r("worker.main", "queue.main"), r("worker.main", "db.main"), r("api.main", "queue.main"),
		r("api.main", "mail.main"), r("api.main", "search.main")}
	return append(rs, extra...)
}

func keepRoutes(in Input) Input {
	ids := map[string]bool{}
	for _, c := range in.Containers {
		ids[c.ID] = true
	}
	var rs []Route
	for _, r := range in.Routes {
		if ids[r.From] && ids[r.To] {
			rs = append(rs, r)
		}
	}
	in.Routes = rs
	return in
}

func scenarioSolo() Input {
	return keepRoutes(Input{
		Hosts: []Host{hMac},
		Containers: []Container{c("web", "main", "mac"), c("api", "main", "mac"), c("db", "main", "mac"),
			c("cache", "main", "mac"), c("worker", "main", "mac"), c("mail", "main", "mac")},
		Routes: mainRoutes(),
	})
}

func scenarioTwo() Input {
	return keepRoutes(Input{
		Hosts: []Host{hMac, hNas},
		Containers: []Container{c("web", "main", "mac"), c("mail", "main", "mac"), c("worker", "main", "mac"),
			c("api", "main", "nas"), c("db", "main", "nas"), c("cache", "main", "nas"),
			c("queue", "main", "nas"), c("search", "main", "nas")},
		Links:  []Link{{A: "mac", B: "nas", Kind: LinkDirect, LatencyMS: 2}},
		Routes: mainRoutes(),
	})
}

func threeHosts() []Container {
	return []Container{c("web", "main", "mac"), c("mail", "main", "mac"), c("api", "main", "nas"),
		c("db", "main", "nas"), c("cache", "main", "nas"), c("files", "main", "nas"),
		c("search", "main", "nas"), c("worker", "main", "edge"), c("queue", "main", "edge")}
}

func threeLinks() []Link {
	return []Link{{A: "mac", B: "nas", Kind: LinkP2P, LatencyMS: 4}, {A: "mac", B: "edge", Kind: LinkDirect, LatencyMS: 38},
		{A: "nas", B: "edge", Kind: LinkRelayed, LatencyMS: 61}}
}

func scenarioNowt() Input {
	return keepRoutes(Input{
		Hosts: []Host{hMac, hNas, hEdge}, Hub: &Hub{ID: "hub", On: "edge"},
		Containers: threeHosts(), Links: threeLinks(), Routes: mainRoutes(r("api.main", "files.main")),
	})
}

func scenarioOffline() Input {
	in := scenarioNowt()
	nas := hNas
	nas.Online = false
	in.Hosts = []Host{hMac, nas, hEdge}
	in.Containers = append(in.Containers, c("api", "fb", "mac"), c("db", "fb", "nas"), c("web", "fct", "mac"), c("pdf", "ip", "edge"))
	in.Routes = append(in.Routes, r("api.fb", "db.fb"), r("api.fb", "cache.main"), r("api.fb", "queue.main"))
	return in
}

func scenarioMany() Input {
	hosts := []Host{hMac, hNas, hEdge,
		{ID: "pg", Name: "pg-shared", Kind: KindTeam, Online: true}, {ID: "build", Name: "build-1", Kind: KindTeam, Online: true},
		{ID: "h2", Name: "hetzner-2", Kind: KindServer, Online: true}, {ID: "h1", Name: "hetzner-1", Kind: KindServer, Online: true},
		{ID: "farm", Name: "mac-farm-1", Kind: KindTeam, Online: true}}
	cs := []Container{c("web", "main", "mac"), c("mail", "main", "mac"), c("api", "main", "nas"), c("cache", "main", "nas"),
		c("files", "main", "nas"), c("db", "main", "pg"), c("search", "main", "h1"), c("worker", "main", "edge"), c("queue", "main", "edge")}
	for _, x := range [][3]string{
		{"api", "fb", "mac"}, {"db", "fb", "nas"}, {"web", "fct", "mac"}, {"db", "fct", "nas"}, {"pdf", "ip", "edge"},
		{"worker", "ip", "build"}, {"search", "sv2", "h1"}, {"api", "sv2", "h1"}, {"api", "tax", "build"}, {"db", "tax", "pg"},
		{"web", "dep", "h2"}, {"api", "dep", "h2"}, {"worker", "dep", "h2"}, {"api", "cp", "farm"}, {"db", "cp", "farm"},
		{"mail", "mr", "build"}, {"worker", "ec", "h2"}, {"db", "pg17", "pg"}, {"api", "wh", "farm"}, {"queue", "wh", "farm"},
		{"queue", "qa", "h1"}, {"worker", "qa", "h1"}} {
		cs = append(cs, c(x[0], x[1], x[2]))
	}
	return keepRoutes(Input{
		Hosts: hosts, Hub: &Hub{ID: "hub", On: "edge"}, Containers: cs,
		Links: []Link{{A: "mac", B: "nas", Kind: LinkP2P, LatencyMS: 4}, {A: "nas", B: "edge", Kind: LinkRelayed, LatencyMS: 61},
			{A: "nas", B: "pg", Kind: LinkDirect, LatencyMS: 19}, {A: "nas", B: "h1", Kind: LinkRelayed, LatencyMS: 88},
			{A: "edge", B: "pg", Kind: LinkDirect, LatencyMS: 22}},
		Routes: mainRoutes(r("api.main", "files.main")),
	})
}

// scenarioFleet is n hosts with m containers spread over them, a ring of
// links (every third relayed) and routes along each link.
func scenarioFleet(n, m int) Input {
	in := Input{}
	if n > 1 {
		in.Hub = &Hub{ID: "hub", On: "s01"}
	}
	in.Hosts = append(in.Hosts, hMac)
	for i := 1; i < n; i++ {
		kind := KindServer
		if i%3 == 0 {
			kind = KindTeam
		}
		in.Hosts = append(in.Hosts, Host{ID: fmt.Sprintf("s%02d", i), Name: fmt.Sprintf("srv-%02d", i), Kind: kind, Online: i%7 != 0})
	}
	for j := range m {
		h := in.Hosts[(j*7)%n].ID
		in.Containers = append(in.Containers, c(fmt.Sprintf("svc%03d", j), fmt.Sprintf("wt%d", j%5), h))
	}
	for i := range n {
		a, b := in.Hosts[i].ID, in.Hosts[(i+1)%n].ID
		kind := LinkDirect
		if i%3 == 2 {
			kind = LinkRelayed
		}
		if a != b {
			in.Links = append(in.Links, Link{A: a, B: b, Kind: kind, LatencyMS: float64(5 + i)})
		}
	}
	on := map[string][]string{}
	for _, c := range in.Containers {
		on[c.Host] = append(on[c.Host], c.ID)
	}
	for i := range n {
		a, b := on[in.Hosts[i].ID], on[in.Hosts[(i+1)%n].ID]
		if len(a) > 0 && len(b) > 0 && n > 1 {
			in.Routes = append(in.Routes, r(a[0], b[0]))
		}
		if len(a) > 1 {
			in.Routes = append(in.Routes, r(a[0], a[len(a)-1]))
		}
	}
	return in
}

// scenarioHubbed is this Mac running six services, two empty servers
// and a hub on its own, each server reached over the hub: a person who
// has joined a hub and added a VM and a cluster.
func scenarioHubbed() Input {
	return keepRoutes(Input{
		Hosts: []Host{hMac, {ID: "do", Name: "do", Kind: KindServer, Online: true}, {ID: "doks", Name: "doks", Kind: KindServer, Online: true}},
		Hub:   &Hub{ID: "hub"},
		Containers: []Container{c("web", "main", "mac"), c("api", "main", "mac"), c("db", "main", "mac"),
			c("cache", "main", "mac"), c("worker", "main", "mac"), c("mail", "main", "mac")},
		Links:  []Link{{A: "mac", B: "do", Kind: LinkRelayed}, {A: "mac", B: "doks", Kind: LinkRelayed}},
		Routes: mainRoutes(),
	})
}

type scenario struct {
	name string
	in   Input
}

func scenarios() []scenario {
	return []scenario{
		{"solo", scenarioSolo()}, {"two", scenarioTwo()}, {"nowt", scenarioNowt()}, {"offline", scenarioOffline()},
		{"many", scenarioMany()}, {"fleet8", scenarioFleet(8, 40)}, {"fleet20", scenarioFleet(20, 120)},
		{"one-host-100", scenarioFleet(1, 100)}, {"hubbed", scenarioHubbed()},
		{"lone", loneInput(false)}, {"lone-moved", loneInput(true)},
	}
}
