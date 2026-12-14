package engine

import (
	"archive/tar"
	"bytes"
	"io"
	"strings"
	"testing"
)

func archive(t *testing.T, entries ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, e := range entries {
		name, body, _ := strings.Cut(e, "=")
		h := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg, Uid: 999}
		if strings.HasSuffix(name, "/") {
			h = &tar.Header{Name: name, Mode: 0o700, Typeflag: tar.TypeDir, Uid: 999}
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCheckVolumeArchive_Entries_CopiedOrRefused(t *testing.T) {
	t.Parallel()
	good := archive(t, "v/", "v/PG_VERSION=17\n", "v/base/1=data")
	tests := []struct {
		name    string
		in      []byte
		wantErr string
	}{
		{name: "whole volume", in: good},
		{name: "empty volume", in: archive(t, "v/")},
		{name: "cut mid header", in: good[:1536+100], wantErr: "volume archive"},
		{name: "outside the volume", in: archive(t, "v/", "etc/passwd=x"), wantErr: "outside the volume"},
		{name: "climbs out", in: archive(t, "v/../etc/x=y"), wantErr: "outside the volume"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := CheckVolumeArchive(tar.NewReader(bytes.NewReader(tt.in)), tar.NewWriter(&out))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tr := tar.NewReader(&out)
			var names []string
			for {
				h, err := tr.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if h.Uid != 999 {
					t.Errorf("%s: uid %d", h.Name, h.Uid)
				}
				names = append(names, h.Name)
			}
			if len(names) == 0 || names[0] != "v/" {
				t.Errorf("names = %q", names)
			}
		})
	}
}

func TestCheckVolumeArchive_OwnerNames_Dropped(t *testing.T) {
	t.Parallel()
	var in bytes.Buffer
	tw := tar.NewWriter(&in)
	_ = tw.WriteHeader(&tar.Header{Name: "v/f", Mode: 0o600, Typeflag: tar.TypeReg, Uid: 999, Uname: "postgres", Gname: "postgres"})
	_ = tw.Close()
	var out bytes.Buffer
	if err := CheckVolumeArchive(tar.NewReader(&in), tar.NewWriter(&out)); err != nil {
		t.Fatal(err)
	}
	h, err := tar.NewReader(&out).Next()
	if err != nil || h.Uname != "" || h.Gname != "" || h.Uid != 999 {
		t.Errorf("header = %+v, %v", h, err)
	}
}
