package wire

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestGateSpec_Settings_DroppedOrRefused(t *testing.T) {
	t.Parallel()
	full := ServiceSpec{Service: "api", Memory: 1 << 30, NanoCPUs: 2e9, Sleep: "10m", DependsOn: []string{"db"},
		VolumeRequests: map[string]int64{"data": 1 << 30}}
	all := func(string) bool { return true }
	none := func(string) bool { return false }
	but := func(missing string) func(string) bool { return func(f string) bool { return f != missing } }
	tmpfsVol := map[string]VolumeOptions{"dx_k_prefix": {DriverOpts: map[string]string{"type": "tmpfs", "device": "tmpfs"}}}
	tests := []struct {
		name     string
		spec     ServiceSpec
		has      func(string) bool
		dropped  []string // features whose settings were dropped
		refused  string   // the feature a refusal names
		wantSpec func(ServiceSpec) bool
	}{
		{"node has everything", full, all, nil, "", func(s ServiceSpec) bool {
			return s.Memory == full.Memory && s.Sleep == "10m" && len(s.VolumeRequests) == 1
		}},
		{"no limits", full, but(FeatLimits), []string{FeatLimits}, "", func(s ServiceSpec) bool { return s.Memory == 0 && s.NanoCPUs == 0 && s.Sleep == "10m" }},
		{"no idle sleep", full, but(FeatIdleSleep), []string{FeatIdleSleep}, "", func(s ServiceSpec) bool { return s.Sleep == "" && s.DependsOn == nil && s.Memory != 0 }},
		{"no volume sizes", full, but(FeatVolumeSizes), []string{FeatVolumeSizes}, "", func(s ServiceSpec) bool { return s.VolumeRequests == nil }},
		{"nothing, plain spec", ServiceSpec{Service: "web", DependsOn: []string{"db"}}, none, nil, "", func(s ServiceSpec) bool { return s.DependsOn == nil }},
		{"nothing, every optional setting", full, none, []string{FeatLimits, FeatIdleSleep, FeatVolumeSizes}, "", nil},
		{"job on a node without jobs", ServiceSpec{Service: "migrate", Job: true}, but(FeatJobs), nil, FeatJobs, nil},
		{"environment on a node without them", ServiceSpec{Service: "api", Environment: "staging"}, but(FeatEnvironments), nil, FeatEnvironments, nil},
		{"run options on a node without them", ServiceSpec{Service: "api", Run: &RunOptions{WorkingDir: "/src"}}, but(FeatRunOptions), nil, FeatRunOptions, nil},
		{"run options on a node with them", ServiceSpec{Service: "api", Run: &RunOptions{WorkingDir: "/src"}}, all, nil, "", func(s ServiceSpec) bool { return s.Run.WorkingDir == "/src" }},
		{"network of a service on a node without it", ServiceSpec{Service: "dashboard", NetworkOf: "server"}, but(FeatNetworkOf), nil, FeatNetworkOf, nil},
		{"network of a service on a node with it", ServiceSpec{Service: "dashboard", NetworkOf: "server"}, all, nil, "", func(s ServiceSpec) bool { return s.NetworkOf == "server" }},
		{"aliases on a node without them", ServiceSpec{Service: "db", Aliases: []string{"app-db"}}, but(FeatAliases), []string{FeatAliases}, "", func(s ServiceSpec) bool { return s.Aliases == nil }},
		{"aliases on a node with them", ServiceSpec{Service: "db", Aliases: []string{"app-db"}}, all, nil, "", func(s ServiceSpec) bool { return len(s.Aliases) == 1 }},
		{"volume options on a node without them", ServiceSpec{Service: "kong", VolumeOptions: tmpfsVol}, but(FeatVolumeOptions), []string{FeatVolumeOptions}, "", func(s ServiceSpec) bool { return s.VolumeOptions == nil }},
		{"volume options on a node with them", ServiceSpec{Service: "kong", VolumeOptions: tmpfsVol}, all, nil, "", func(s ServiceSpec) bool { return s.VolumeOptions["dx_k_prefix"].DriverOpts["type"] == "tmpfs" }},
		{"empty run options anywhere", ServiceSpec{Service: "api", Run: &RunOptions{PullPolicy: PullMissing}}, none, nil, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, dropped, err := GateSpec(tt.spec, "pg", Version{Build: "0.1.0", Proto: 1}, tt.has)
			if tt.refused != "" {
				var fe *FeatureError
				if !errors.As(err, &fe) || fe.Feature != tt.refused || !errors.Is(err, ErrNoFeature) {
					t.Fatalf("err = %v, want a refusal for %s", err, tt.refused)
				}
				f, _ := LookupFeature(tt.refused)
				if !strings.Contains(err.Error(), "pg can't") || !strings.Contains(err.Error(), "needs displacer "+f.Since+" or newer") {
					t.Errorf("message %q doesn't name the node and release", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var feats []string
			for _, d := range dropped {
				feats = append(feats, d.Feature)
			}
			if !slices.Equal(feats, tt.dropped) {
				t.Errorf("dropped %v, want %v", feats, tt.dropped)
			}
			if tt.wantSpec != nil && !tt.wantSpec(got) {
				t.Errorf("spec = %+v", got)
			}
		})
	}
}

func TestNeed_Versions_RefusesOnlyAKnownLack(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		v      Version
		refuse bool
	}{
		{"has it", Version{Proto: 1, Features: []string{FeatStats}}, false},
		{"lacks it", Version{Build: "0.1.0", Proto: 1}, true},
		{"legacy is tried", Version{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Need("pg", tt.v, FeatStats)
			if (err != nil) != tt.refuse {
				t.Errorf("Need = %v, want refusal %v", err, tt.refuse)
			}
		})
	}
}

func TestCompare_Peers_StateAndLacks(t *testing.T) {
	t.Parallel()
	this := Version{Build: "0.2.0", Proto: 1, MinProto: 1, Features: []string{"a", "b"}}
	tests := []struct {
		name   string
		peer   Version
		shown  []string
		probed bool
		state  string
		lacks  []string
	}{
		{"same", Version{Build: "0.2.0", Proto: 1, Features: []string{"a", "b"}}, nil, false, CompatOK, nil},
		{"older", Version{Build: "0.1.0", Proto: 1, Features: []string{"a"}}, nil, false, CompatOlder, []string{"b"}},
		{"newer", Version{Build: "0.3.0", Proto: 1, Features: []string{"a", "b", "c"}}, nil, false, CompatNewer, nil},
		{"legacy not probed", Version{}, nil, false, CompatOlder, nil},
		{"legacy probed", Version{}, []string{"a"}, true, CompatOlder, []string{"b"}},
		{"outside the window", Version{Build: "5.0.0", Proto: 5, MinProto: 4}, nil, false, CompatIncompatible, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Compare("laptop", this, "pg", tt.peer, tt.shown, tt.probed)
			if c.State != tt.state || !slices.Equal(c.Lacks, tt.lacks) || c.Note == "" {
				t.Errorf("Compare = %+v, want %s lacking %v", c, tt.state, tt.lacks)
			}
		})
	}
}

func TestGateBuild_ArgsAndTarget_RefusedWithoutFeature(t *testing.T) {
	t.Parallel()
	all := func(string) bool { return true }
	none := func(string) bool { return false }
	for _, tc := range []struct {
		name    string
		b       BuildParams
		has     func(string) bool
		refused bool
	}{
		{"plain build anywhere", BuildParams{Tag: "t"}, none, false},
		{"args without the feature", BuildParams{Tag: "t", Args: map[string]string{"A": "b"}}, none, true},
		{"target without the feature", BuildParams{Tag: "t", Target: "dev"}, none, true},
		{"both with the feature", BuildParams{Tag: "t", Args: map[string]string{"A": "b"}, Target: "dev"}, all, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := GateBuild(tc.b, "api", "pg", Version{Build: "0.1.0", Proto: 1}, tc.has)
			var fe *FeatureError
			if got := errors.As(err, &fe) && fe.Feature == FeatBuildArgs; got != tc.refused {
				t.Fatalf("err = %v, refused %v", err, tc.refused)
			}
			if tc.refused && !strings.Contains(err.Error(), "pg can't build api with its build.args") {
				t.Errorf("message %q", err)
			}
		})
	}
}
