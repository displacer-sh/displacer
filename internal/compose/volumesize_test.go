package compose

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseVolumeSize_Forms_Bytes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   any
		want int64
		bad  bool
	}{
		{"gibibytes", "20Gi", 20 << 30, false},
		{"short", "20g", 20 << 30, false},
		{"with b", "512MiB", 512 << 20, false},
		{"bytes as a number", 1048576, 1 << 20, false},
		{"zero", "0", 0, true},
		{"words", "big", 0, true},
		{"negative", -5, 0, true},
		{"float", 1.5, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseVolumeSize(tt.in)
			if (err != nil) != tt.bad || got != tt.want {
				t.Errorf("parseVolumeSize(%v) = %d, %v; want %d, bad %v", tt.in, got, err, tt.want, tt.bad)
			}
		})
	}
}

func TestLoad_VolumeSize_OnNamedMounts(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  db:
    image: postgres
    volumes: ["pgdata:/var/lib/postgresql/data", "cache:/cache", "./init:/init"]
  worker:
    image: x
    volumes: ["pgdata:/data:ro"]
volumes:
  pgdata:
    x-displacer: {size: 20Gi}
  cache: {}
`)
	db := p.Services["db"].Volumes
	if db[0].Size != 20<<30 || db[1].Size != 0 || db[2].Size != 0 {
		t.Errorf("db volumes = %+v", db)
	}
	if w := p.Services["worker"].Volumes; w[0].Size != 20<<30 {
		t.Errorf("worker volumes = %+v", w)
	}
}

func TestLoad_BadVolumeSize_Refused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := filepath.Join(dir, "compose.yaml")
	yml := "services: {db: {image: x, volumes: [\"d:/d\"]}}\nvolumes: {d: {x-displacer: {size: lots}}}\n"
	if err := os.WriteFile(f, []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(f); err == nil {
		t.Error("size lots accepted")
	}
}

func TestLoad_VolumeCache_OnNamedMounts(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  check:
    image: golang
    volumes: ["gocache:/cache", "data:/data", "./src:/src"]
volumes:
  gocache:
    x-displacer: {cache: true, size: 10Gi}
  data: {}
`)
	v := p.Services["check"].Volumes
	if !v[0].Cache || v[0].Size != 10<<30 || v[1].Cache || v[2].Cache {
		t.Errorf("check volumes = %+v", v)
	}
}
