package demo

import "displacer.sh/displacer/internal/wire"

// platforms are what the servers said they run on: edge-fra is a
// Kubernetes cluster at DigitalOcean, the Hetzner servers are cloud VMs,
// and devbox is a Mac, which names no cloud.
var platforms = map[string]*wire.Platform{
	"devbox":    {Engine: "docker"},
	"edge-fra":  {Engine: "kubernetes", Provider: "digitalocean"},
	"hetzner-1": {Engine: "docker", Provider: "hetzner", VM: true},
	"hetzner-2": {Engine: "docker", Provider: "hetzner", VM: true},
}
