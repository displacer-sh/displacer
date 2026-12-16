package node

import (
	"io/fs"
	"strings"

	"displacer.sh/displacer/internal/wire"
)

// dmiVendors maps what a cloud's virtual machines report as their system
// vendor in DMI to the cloud's host mark key.
var dmiVendors = []struct{ vendor, key string }{
	{"digitalocean", "digitalocean"},
	{"amazon ec2", "aws"},
	{"google", "googlecloud"},
	{"hetzner", "hetzner"},
	{"vultr", "vultr"},
	{"linode", "akamai"},
	{"akamai", "akamai"},
	{"scaleway", "scaleway"},
	{"ovh", "ovh"},
	{"alibaba cloud", "alibabacloud"},
}

// hostPlatform is what a Linux machine says about itself under root (the
// filesystem's root, "/" in production): the cloud from its DMI vendor or
// BIOS, a Raspberry Pi from its device tree, and whether it's a virtual
// machine from the CPU's hypervisor flag or a cloud's vendor. A cloud's
// machine is taken to be a VM: its bare-metal servers report the board's
// maker instead.
func hostPlatform(root fs.FS) (provider string, vm bool) {
	read := func(name string) string {
		b, err := fs.ReadFile(root, name)
		if err != nil {
			return ""
		}
		return strings.ToLower(strings.TrimSpace(strings.TrimRight(string(b), "\x00")))
	}
	vendor := read("sys/class/dmi/id/sys_vendor")
	for _, v := range dmiVendors {
		if strings.HasPrefix(vendor, v.vendor) {
			return v.key, true
		}
	}
	// An older EC2 instance runs on Xen and says so only in its BIOS.
	if strings.Contains(read("sys/class/dmi/id/bios_version"), "amazon") {
		return "aws", true
	}
	if strings.HasPrefix(read("sys/firmware/devicetree/base/model"), "raspberry pi") {
		return "raspberrypi", false
	}
	for line := range strings.Lines(read("proc/cpuinfo")) {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "flags" {
			return "", strings.Contains(" "+strings.TrimSpace(v)+" ", " hypervisor ")
		}
	}
	return "", false
}

// platformOf is what this node runs on: its engine kind, and the cloud,
// which a cluster's engine names (provider) and a Linux server's own
// files under root say. Elsewhere, such as a Mac's VM, it names no cloud.
func platformOf(kind, provider string, linux bool, root fs.FS) *wire.Platform {
	p := &wire.Platform{Engine: kind, Provider: provider}
	if p.Provider == "" && kind == "docker" && linux {
		p.Provider, p.VM = hostPlatform(root)
	}
	return p
}
