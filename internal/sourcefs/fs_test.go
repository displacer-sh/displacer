package sourcefs

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWrite_PathsOutsideTheCopy_Refused(t *testing.T) {
	outside := t.TempDir()
	tests := []struct {
		name  string
		setup func(dir string)
		entry string
	}{
		{"parent", nil, "../escaped"},
		{"absolute", nil, filepath.Join(outside, "escaped")},
		{"through a symlink", func(dir string) {
			if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
		}, "link/escaped"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.setup != nil {
				tt.setup(dir)
			}
			var buf bytes.Buffer
			tw := tar.NewWriter(&buf)
			_ = tw.WriteHeader(&tar.Header{Name: tt.entry, Typeflag: tar.TypeReg, Mode: 0o644, Size: 1})
			_, _ = tw.Write([]byte("x"))
			_ = tw.Close()
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			_, _ = Write(root, tar.NewReader(&buf), os.Getuid(), os.Getgid())
			if _, err := os.Stat(filepath.Join(outside, "escaped")); err == nil {
				t.Fatalf("%s was written outside the copy", tt.entry)
			}
		})
	}
}

func TestLookupUser_Table(t *testing.T) {
	passwd := "root:x:0:0:root:/root:/bin/sh\nnode:x:1000:1000::/home/node:/bin/sh\napp:x:1001:2000::/app:/bin/sh\n"
	tests := []struct {
		name     string
		want     [2]int
		wantFail bool
	}{
		{"node", [2]int{1000, 1000}, false},
		{"1001", [2]int{1001, 2000}, false},
		{"4242", [2]int{4242, 0}, false}, // not in passwd: gid 0, as Docker gives it
		{"nobody", [2]int{}, true},
	}
	for _, tt := range tests {
		uid, gid, err := LookupUser(passwd, tt.name)
		if (err != nil) != tt.wantFail || (err == nil && [2]int{uid, gid} != tt.want) {
			t.Errorf("LookupUser(%q) = %d, %d, %v; want %v (fail %v)", tt.name, uid, gid, err, tt.want, tt.wantFail)
		}
	}
	if g, err := LookupGroup("staff:x:50:\n", "staff"); err != nil || g != 50 {
		t.Errorf("LookupGroup(staff) = %d, %v", g, err)
	}
	if _, err := LookupGroup("", "missing"); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Errorf("LookupGroup(missing) = %v, want an error", err)
	}
}
