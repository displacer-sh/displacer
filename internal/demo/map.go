package demo

import (
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/maplayout"
)

// MapExtra: what the Map needs that the daemon doesn't report yet.
// Latency, team machines and links between servers are made up here. On
// the real daemon they're left out and the Map draws without them.

// mapDeps are the demo's services' dependencies, by service name; the
// world's services declare none.
func mapDeps() map[string][]string {
	return map[string][]string{
		"web":       {"api"},
		"api":       {"db", "cache", "queue", "mail", "search", "qdrant"},
		"worker":    {"queue", "db"},
		"gateway":   {"api"},
		"scheduler": {"queue"},
		"embedder":  {"qdrant"},
		"reranker":  {"qdrant"},
		"notifier":  {"queue"},
		"exporter":  {"db"},
		"metrics":   {"db"},
		"auth":      {"db"},
		"proxy":     {"web"},
	}
}

// mapLatency is each pair's round trip in ms, the pair's names sorted.
func mapLatency() map[[2]string]float64 {
	return map[[2]string]float64{
		{"laptop", "devbox"}:    4,
		{"edge-fra", "laptop"}:  38,
		{"hetzner-1", "laptop"}: 22,
		{"hetzner-2", "laptop"}: 88,
		{"edge-fra", "devbox"}:  61,
	}
}

// MapExtra is the same for every project: the world's machines are shared.
func (d *Daemon) MapExtra(string) daemon.MapExtra {
	return daemon.MapExtra{
		Latency: mapLatency(),
		Links: []maplayout.Link{
			{A: "devbox", B: "edge-fra", Kind: maplayout.LinkRelayed},
			{A: "devbox", B: "hetzner-1", Kind: maplayout.LinkP2P},
		},
		Team:      map[string]bool{"hetzner-2": true},
		HubOn:     "edge-fra",
		DependsOn: mapDeps(),
	}
}
