package kube

import "strings"

// providers maps a node's provider ID scheme, which its cloud's controller
// sets ("digitalocean://123"), to the cloud's host mark key.
var providers = map[string]string{
	"alicloud":     "alibabacloud",
	"aws":          "aws",
	"digitalocean": "digitalocean",
	"gce":          "googlecloud",
	"hcloud":       "hetzner",
	"linode":       "akamai",
	"ovhcloud":     "ovh",
	"scaleway":     "scaleway",
	"vultr":        "vultr",
}

// providerOf is the cloud a node's provider ID names, or "" for one it
// doesn't know (k3s's own, kind's, none at all).
func providerOf(id string) string {
	scheme, _, ok := strings.Cut(id, "://")
	if !ok {
		return ""
	}
	return providers[strings.ToLower(scheme)]
}
