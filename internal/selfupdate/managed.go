package selfupdate

import (
	"os"
	"path/filepath"
	"strings"
)

// ManagedFile is where a package puts the name of the package manager that
// installed it, relative to the binary's directory: /usr/share/displacer/
// managed-by beside /usr/bin/displacer, or a Homebrew keg's share/ beside
// its bin/. A binary a package manager owns is that manager's to replace,
// so an agent running one reports new releases and never replaces itself.
const ManagedFile = "../share/displacer/managed-by"

// ManagedBy is the package manager that installed exe, symlinks resolved,
// as its marker names it: "apt", "rpm", "homebrew". It's empty for a binary
// installed by hand, or when exe is empty and this process's can't be found.
func ManagedBy(exe string) string {
	if exe == "" {
		self, err := os.Executable()
		if err != nil {
			return ""
		}
		exe = self
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(exe), filepath.FromSlash(ManagedFile)))
	if err != nil {
		return ""
	}
	name, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	return strings.TrimSpace(name)
}

// UpgradeHint says how to update a binary that manager installed.
func UpgradeHint(manager string) string {
	switch manager {
	case "apt":
		return "sudo apt update && sudo apt install --only-upgrade displacer"
	case "rpm":
		return "sudo dnf upgrade displacer"
	case "homebrew":
		return "brew upgrade displacer"
	default:
		return "update it with " + manager
	}
}
