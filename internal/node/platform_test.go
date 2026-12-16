package node

import (
	"testing"
	"testing/fstest"

	"displacer.sh/displacer/internal/wire"
)

func TestHostPlatform_Files_CloudAndVM(t *testing.T) {
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	tests := []struct {
		name     string
		files    fstest.MapFS
		provider string
		vm       bool
	}{
		{"droplet", fstest.MapFS{"sys/class/dmi/id/sys_vendor": file("DigitalOcean\n")}, "digitalocean", true},
		{"ec2 nitro", fstest.MapFS{"sys/class/dmi/id/sys_vendor": file("Amazon EC2\n")}, "aws", true},
		{"ec2 xen", fstest.MapFS{"sys/class/dmi/id/sys_vendor": file("Xen\n"),
			"sys/class/dmi/id/bios_version": file("4.11.amazon\n")}, "aws", true},
		{"gce", fstest.MapFS{"sys/class/dmi/id/sys_vendor": file("Google\n")}, "googlecloud", true},
		{"hetzner cloud", fstest.MapFS{"sys/class/dmi/id/sys_vendor": file("Hetzner\n")}, "hetzner", true},
		{"raspberry pi", fstest.MapFS{"sys/firmware/devicetree/base/model": file("Raspberry Pi 5 Model B Rev 1.0\x00")},
			"raspberrypi", false},
		{"other vm", fstest.MapFS{"sys/class/dmi/id/sys_vendor": file("QEMU\n"),
			"proc/cpuinfo": file("processor\t: 0\nflags\t\t: fpu vme hypervisor lahf_lm\n")}, "", true},
		{"metal", fstest.MapFS{"sys/class/dmi/id/sys_vendor": file("Supermicro\n"),
			"proc/cpuinfo": file("flags\t\t: fpu vme lahf_lm\n")}, "", false},
		{"nothing", fstest.MapFS{}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, vm := hostPlatform(tt.files)
			if p != tt.provider || vm != tt.vm {
				t.Errorf("hostPlatform = %q, %v; want %q, %v", p, vm, tt.provider, tt.vm)
			}
		})
	}
}

func TestPlatformOf_Engines_WhereTheCloudComesFrom(t *testing.T) {
	droplet := fstest.MapFS{"sys/class/dmi/id/sys_vendor": &fstest.MapFile{Data: []byte("DigitalOcean\n")}}
	tests := []struct {
		name     string
		kind     string
		provider string
		linux    bool
		want     wire.Platform
	}{
		{"docker on a droplet", "docker", "", true, wire.Platform{Engine: "docker", Provider: "digitalocean", VM: true}},
		{"docker on a mac", "docker", "", false, wire.Platform{Engine: "docker"}},
		{"cluster names its cloud", "kubernetes", "aws", true, wire.Platform{Engine: "kubernetes", Provider: "aws"}},
		{"cluster that doesn't", "kubernetes", "", true, wire.Platform{Engine: "kubernetes"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := *platformOf(tt.kind, tt.provider, tt.linux, droplet); got != tt.want {
				t.Errorf("platformOf = %+v, want %+v", got, tt.want)
			}
		})
	}
}
