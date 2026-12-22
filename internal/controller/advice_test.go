package controller

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/defaults"
)

const gb = 1 << 30

func TestAdvise_Base_ReasonsAndExceptions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		file     map[string]string // .displacer.yaml placements
		prefer   map[string]string
		pressure *Pressure
		needs    []string
		phase    string
		want     []string // "action:service:kind"
	}{
		{name: "an inferred store on this machine moves", want: []string{"shift:db:store"}},
		{name: "a store the file keeps here stays", file: map[string]string{"db": "local"}},
		{name: "prefer remote beats the file", file: map[string]string{"db": "local", "api": "local"},
			prefer: map[string]string{"api": defaults.PreferRemote}, want: []string{"shift:api:prefer"}},
		{name: "a needed store stays", needs: []string{"db"}},
		{name: "nothing while starting", phase: StateStarting},
		{name: "pressure moves the biggest until under", file: map[string]string{"db": "local"},
			pressure: &Pressure{MemUsed: 7 * gb, MemTotal: 8 * gb, Threshold: 0.8,
				Mem: map[string]uint64{"dx_demo_laptop_api": 3 * gb, "dx_demo_laptop_web": 1 * gb, "dx_demo_laptop_db": gb / 2}},
			// db is a store, so it goes first; then api, the biggest
			want: []string{"shift:db:pressure", "shift:api:pressure"}},
		{name: "prefer local is never moved", file: map[string]string{"db": "local"}, prefer: map[string]string{"api": defaults.PreferLocal, "db": defaults.PreferLocal},
			pressure: &Pressure{MemUsed: 7 * gb, MemTotal: 8 * gb, Threshold: 0.8,
				Mem: map[string]uint64{"dx_demo_laptop_api": 3 * gb, "dx_demo_laptop_web": 1 * gb}},
			want: []string{"shift:web:pressure"}},
		{name: "under the threshold no pressure advice", file: map[string]string{"db": "local"},
			pressure: &Pressure{MemUsed: 2 * gb, MemTotal: 8 * gb, Threshold: 0.8, Mem: map[string]uint64{"dx_demo_laptop_api": gb}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := testProject("api", "web", "db")
			p.Name, p.Dir = "demo", t.TempDir()
			p.Services["api"].Build = &compose.Build{Context: p.Dir}
			p.Services["db"].Image = "postgres:17"
			var f *defaults.File
			if tt.file != nil || tt.prefer != nil {
				f = &defaults.File{Services: tt.file, Prefer: tt.prefer}
			}
			// Loaded with no server, so db's inferred default is this machine;
			// then a server is paired.
			c := New(Deps{Project: p, Nodes: fakeNodes{local: "laptop", paired: []string{"devbox"}}, Defaults: f})
			if err := c.loadState(); err != nil {
				t.Fatal(err)
			}
			c.remote, c.phase = "devbox", tt.phase
			if tt.pressure != nil {
				c.SetPressure(*tt.pressure)
			}
			for _, n := range tt.needs {
				c.needs[n] = Need{Intent: IntentEdit}
			}
			var got []string
			for _, a := range c.advise(t.Context(), nil) {
				got = append(got, a.Action+":"+a.Service+":"+a.Kind)
				if a.To != "devbox" || !strings.Contains(a.Reason, a.Service) {
					t.Errorf("item %+v", a)
				}
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Errorf("advice = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNeed_BadInput_Errors(t *testing.T) {
	t.Parallel()
	p := testProject("api")
	c := New(Deps{Project: p, Nodes: fakeNodes{local: "laptop"}})
	if _, err := c.Need(t.Context(), "nope", IntentEdit); err == nil || !strings.Contains(err.Error(), "unknown service") {
		t.Errorf("unknown service: %v", err)
	}
	if _, err := c.Need(t.Context(), "api", "deploy"); err == nil || !strings.Contains(err.Error(), "intent") {
		t.Errorf("bad intent: %v", err)
	}
	if _, err := c.Done(t.Context(), "api"); err == nil || !strings.Contains(err.Error(), "isn't marked") {
		t.Errorf("done without need: %v", err)
	}
}
