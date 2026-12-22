package sourcefs

import (
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// A bind mount on the laptop lets the container write its source as
// whatever user it runs as: the Mac's file share doesn't check. A copy is
// an ordinary directory, so before the service starts its node gives the
// copy to the user the service runs as, and Write writes as that owner
// from then on. Without that a service that runs as a user other than
// root couldn't write snapshots, caches or a lockfile into its source, and
// tests that pass on the laptop would fail on a server.

// Own gives everything in root to uid and gid, when its top directory
// belongs to someone else.
func Own(root *os.Root, uid, gid int) error {
	ou, og, err := Owner(root)
	if err != nil {
		return err
	}
	if ou == uid && og == gid {
		return nil
	}
	return fs.WalkDir(root.FS(), ".", func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return nil // gone since it was listed
		}
		return root.Lchown(p, uid, gid)
	})
}

// Resolve is the uid and gid a process gets from a container user (compose's
// user:, else its image's) given the image's /etc/passwd and /etc/group:
// by number or by name. A number that isn't in /etc/passwd gets gid 0, as
// Docker gives it.
func Resolve(user, passwd, group string) (int, int, error) {
	name, grp, _ := strings.Cut(user, ":")
	if name == "" {
		name = "0"
	}
	uid, gid, err := LookupUser(passwd, name)
	if err != nil {
		return 0, 0, err
	}
	if grp != "" {
		if gid, err = LookupGroup(group, grp); err != nil {
			return 0, 0, err
		}
	}
	return uid, gid, nil
}

// LookupUser finds name (a user name or a uid) in an /etc/passwd.
func LookupUser(passwd, name string) (int, int, error) {
	n, numErr := strconv.Atoi(name)
	for line := range strings.Lines(passwd) {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) < 4 || (f[0] != name && f[2] != name) {
			continue
		}
		uid, err1 := strconv.Atoi(f[2])
		gid, err2 := strconv.Atoi(f[3])
		if err1 == nil && err2 == nil {
			return uid, gid, nil
		}
	}
	if name == "root" {
		return 0, 0, nil
	}
	if numErr == nil && n >= 0 {
		return n, 0, nil
	}
	return 0, 0, fmt.Errorf("user %q isn't in the image's /etc/passwd", name)
}

// LookupGroup finds name (a group name or a gid) in an /etc/group.
func LookupGroup(groups, name string) (int, error) {
	if n, err := strconv.Atoi(name); err == nil && n >= 0 {
		return n, nil
	}
	for line := range strings.Lines(groups) {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) >= 3 && f[0] == name {
			return strconv.Atoi(f[2])
		}
	}
	return 0, fmt.Errorf("group %q isn't in the image's /etc/group", name)
}
