package controller

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestAdoption_RunningContainers_KeptOnlyWhenUnchanged(t *testing.T) {
	t.Parallel()
	p := plan{slots: map[string]want{
		"laptop/api": {real: true},
		"laptop/db":  {target: "pg", proj: "demo"},
		"laptop/web": {real: true},
	}}
	fps := map[string]string{"api": "fp-api", "web": "fp-web"}
	svc := func(name, state, fp string) wire.ContainerState {
		return wire.ContainerState{Service: name, Role: "service", State: state, Fingerprint: fp}
	}
	tests := []struct {
		name      string
		have      []wire.ContainerState
		wantKeep  []string
		wantStale []string
	}{
		{"unchanged and running: kept", []wire.ContainerState{svc("api", "running", "fp-api")}, []string{"laptop/api"}, nil},
		{"unchanged and asleep: kept", []wire.ContainerState{svc("web", "asleep", "fp-web")}, []string{"laptop/web"}, nil},
		{"source or spec changed: started again", []wire.ContainerState{svc("api", "running", "fp-old")}, nil, nil},
		{"no fingerprint label (older build): started again", []wire.ContainerState{svc("api", "running", "")}, nil, nil},
		{"exited: started again", []wire.ContainerState{svc("api", "exited", "fp-api")}, nil, nil},
		{"real where the plan wants a proxy: removed", []wire.ContainerState{svc("db", "running", "x")}, nil, []string{"db/service"}},
		{"service no longer in the project: removed", []wire.ContainerState{svc("old", "running", "x")}, nil, []string{"old/service"}},
		{"proxy for a planned slot: left to reconcile", []wire.ContainerState{{Service: "db", Role: "proxy", State: "running"}}, nil, nil},
		{"proxy for a gone service: removed", []wire.ContainerState{{Service: "old", Role: "proxy", State: "running"}}, nil, []string{"old/proxy"}},
		{"team's shared server: never touched", []wire.ContainerState{{Service: "pg", Role: "service", State: "running", Shared: "acme"}}, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			keep, stale := adoption("laptop", p, tt.have, func(s string) string { return fps[s] })
			var gotStale []string
			for _, cs := range stale {
				gotStale = append(gotStale, cs.Service+"/"+cs.Role)
			}
			if !reflect.DeepEqual(keep, tt.wantKeep) {
				t.Errorf("keep = %v, want %v", keep, tt.wantKeep)
			}
			if !reflect.DeepEqual(gotStale, tt.wantStale) {
				t.Errorf("stale = %v, want %v", gotStale, tt.wantStale)
			}
		})
	}
}

func TestContextHash_Edits_ChangeOnlyWithContent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Dockerfile", "FROM alpine\nCOPY . /app\n")
	write("main.go", "package main\n")
	write(".dockerignore", "ignored.txt\n")
	hash := func() string {
		t.Helper()
		h, err := contextHash(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	base := hash()
	tests := []struct {
		name   string
		edit   func()
		change bool
	}{
		{"touched, same content", func() {
			later := time.Now().Add(time.Hour)
			_ = os.Chtimes(filepath.Join(dir, "main.go"), later, later)
		}, false},
		{"ignored file added", func() { write("ignored.txt", "x") }, false},
		{"displacer's state written", func() {
			_ = os.MkdirAll(filepath.Join(dir, ".displacer"), 0o755)
			write(".displacer/state.json", "{}")
		}, false},
		{"source edited", func() { write("main.go", "package main\n// edit\n") }, true},
		{"file added", func() { write("new.go", "package main\n") }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.edit()
			got := hash()
			if (got != base) != tt.change {
				t.Errorf("hash changed = %v, want %v", got != base, tt.change)
			}
			base = got
		})
	}
}

func TestSpecFingerprint_Inputs_Differ(t *testing.T) {
	t.Parallel()
	spec := wire.ServiceSpec{Project: "demo", Service: "api", Image: "displacer/demo-api", Env: []string{"A=1"}}
	base := specFingerprint(spec, "src1")
	withEnv := spec
	withEnv.Env = []string{"A=2"}
	withFP := spec
	withFP.Fingerprint = "anything"
	tests := []struct {
		name string
		fp   string
		same bool
	}{
		{"same spec and source", specFingerprint(spec, "src1"), true},
		{"its own fingerprint ignored", specFingerprint(withFP, "src1"), true},
		{"source changed", specFingerprint(spec, "src2"), false},
		{"environment changed", specFingerprint(withEnv, "src1"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if (tt.fp == base) != tt.same {
				t.Errorf("same = %v, want %v", tt.fp == base, tt.same)
			}
		})
	}
}
