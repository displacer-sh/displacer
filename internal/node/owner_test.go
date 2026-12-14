package node

import (
	"maps"
	"slices"
	"testing"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

const alice, bob = "a11ce0000000", "b0b000000000"

func TestScope_OwnedRuntime_KeepsOwnersApartAndRoundTrips(t *testing.T) {
	owned := &Runtime{opts: Options{Owned: true}}
	laptop := &Runtime{}
	tests := []struct {
		name     string
		r        *Runtime
		owner    string
		project  string
		want     string
		wantBack string // the owner unscope gives back
	}{
		{"alice's demo", owned, alice, "demo", alice + ".demo", alice},
		{"bob's demo", owned, bob, "demo", bob + ".demo", bob},
		{"an overlay", owned, alice, "demo.feature-x", alice + ".demo.feature-x", alice},
		{"no owner", owned, "", "demo", "demo", ""},
		{"a laptop isn't owned", laptop, alice, "demo", "demo", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.r.scope(tt.owner, tt.project)
			if got != tt.want {
				t.Fatalf("scope = %q, want %q", got, tt.want)
			}
			o, p := tt.r.unscope(got)
			if o != tt.wantBack || p != tt.project {
				t.Fatalf("unscope(%q) = %q, %q", got, o, p)
			}
		})
	}
}

func TestUnscope_ProjectThatLooksScoped_IsLeftAlone(t *testing.T) {
	r := &Runtime{opts: Options{Owned: true}}
	for _, p := range []string{"demo.feature", "ABCDEF123456.demo", "abc.demo", "demo"} {
		if o, got := r.unscope(p); o != "" || got != p {
			t.Errorf("unscope(%q) = %q, %q", p, o, got)
		}
	}
}

func TestScopeVolume_OwnedRuntime_RenamesOnlyTheProjectsVolumes(t *testing.T) {
	r := &Runtime{opts: Options{Owned: true}}
	tests := []struct{ name, v, want string }{
		{"named volume", "dx_demo_pgdata", "dx_" + alice + ".demo_pgdata"},
		{"anonymous volume", "dx_demo_db_anon0", "dx_" + alice + ".demo_db_anon0"},
		{"another project's", "dx_other_pgdata", "dx_other_pgdata"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := r.scopeVolume(alice, "demo", tt.v)
			if got != tt.want {
				t.Fatalf("scopeVolume = %q, want %q", got, tt.want)
			}
			if back := r.unscopeVolume(r.scope(alice, "demo"), got); back != tt.v {
				t.Fatalf("unscopeVolume = %q, want %q", back, tt.v)
			}
			if got != tt.v && checkVolume(r.scope(alice, "demo"), got) != nil {
				t.Fatalf("%q isn't the scoped project's volume", got)
			}
			if checkVolume(r.scope(bob, "demo"), got) == nil && got != tt.v {
				t.Fatalf("bob's demo may touch alice's %q", got)
			}
		})
	}
}

func TestScopeService_OwnedRuntime_ScopesProjectBuiltImageAndVolumes(t *testing.T) {
	r := &Runtime{opts: Options{Owned: true}}
	tests := []struct {
		name string
		in   wire.ServiceSpec
		want wire.ServiceSpec
	}{
		{
			name: "built image, named volume, bind mount",
			in: wire.ServiceSpec{Project: "demo", Image: "displacer-demo-api:dev", Pull: false,
				Binds: []string{"dx_demo_data:/data", "/srv/conf:/conf:ro"}, VolumeRequests: map[string]int64{"dx_demo_data": 1 << 30}},
			want: wire.ServiceSpec{Project: alice + ".demo", Image: alice + "/displacer-demo-api:dev",
				Binds: []string{"dx_" + alice + ".demo_data:/data", "/srv/conf:/conf:ro"}, VolumeRequests: map[string]int64{"dx_" + alice + ".demo_data": 1 << 30}},
		},
		{
			name: "pulled image is shared",
			in:   wire.ServiceSpec{Project: "demo", Image: "postgres:17", Pull: true},
			want: wire.ServiceSpec{Project: alice + ".demo", Image: "postgres:17", Pull: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := tt.in
			s.Binds = slices.Clone(tt.in.Binds)
			r.scopeService(alice, &s)
			if s.Project != tt.want.Project || s.Image != tt.want.Image || !slices.Equal(s.Binds, tt.want.Binds) ||
				!maps.Equal(s.VolumeRequests, tt.want.VolumeRequests) {
				t.Fatalf("got %+v, want %+v", s, tt.want)
			}
		})
	}
}

func TestOwnerOf_Claim_ControllerCertificateWins(t *testing.T) {
	tests := []struct {
		name  string
		auth  tunnel.Auth
		named string
		want  string
	}{
		{"controller", tunnel.Auth{Kind: "controller", Owner: alice}, bob, alice},
		{"agent peer says", tunnel.Auth{Kind: "peer"}, bob, bob},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ownerOf(&tunnel.Peer{Auth: tt.auth}, tt.named); got != tt.want {
				t.Fatalf("ownerOf = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLabels_OwnedRuntime_NamesTheOwner(t *testing.T) {
	r := &Runtime{Name: "pg", opts: Options{Owned: true}}
	l := r.labels(r.scope(alice, "demo"), "api", "service")
	if l[LabelOwner] != alice || l[LabelProject] != alice+".demo" {
		t.Fatalf("labels = %v", l)
	}
	if n := r.containerName(r.scope(bob, "demo"), "api", "service"); n != "dx_"+bob+".demo_pg_api" {
		t.Fatalf("containerName = %q", n)
	}
}
