package wire

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCheckWindow_Levels_AcceptedOrNamesNodeToUpdate(t *testing.T) {
	t.Parallel()
	v := func(proto, minProto int) Version { return Version{Build: "x", Proto: proto, MinProto: minProto} }
	tests := []struct {
		name        string
		local, peer Version
		update      string // "" when the link is accepted
	}{
		{"same level", v(1, 1), v(1, 1), ""},
		{"legacy peer is level 1", v(1, 1), Version{}, ""},
		{"both legacy", Version{}, Version{}, ""},
		{"peer one level up still answers ours", v(1, 1), v(2, 1), ""},
		{"we are one level up and answer the peer's", v(2, 1), v(1, 1), ""},
		{"peer too old for us", v(3, 2), v(1, 1), "peer"},
		{"legacy peer too old for us", v(2, 2), Version{}, "peer"},
		{"we are too old for the peer", v(1, 1), v(3, 2), "local"},
		{"minProto above proto reads as proto", v(2, 5), v(2, 2), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckWindow("local", tt.local, "peer", tt.peer)
			if tt.update == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			var we *WindowError
			if !errors.As(err, &we) {
				t.Fatalf("err = %v, want a WindowError", err)
			}
			if we.Upgrade != tt.update || !strings.Contains(err.Error(), "update displacer on "+tt.update) {
				t.Errorf("err = %v, want it to name %s", err, tt.update)
			}
		})
	}
}

func TestHello_JSON_VersionInlineAndLegacyWhenAbsent(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(Hello{Version: Version{Build: "1.2.3", Proto: 1, MinProto: 1, Features: []string{"stats"}}, Node: "n"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"build":"1.2.3","proto":1,"minProto":1,"features":["stats"],"node":"n"}`; string(b) != want {
		t.Errorf("Hello = %s, want %s", b, want)
	}
	var old HelloReply
	if err := json.Unmarshal([]byte(`{"node":"agent","stun":"3478"}`), &old); err != nil {
		t.Fatal(err)
	}
	if !old.Legacy() || old.Level() != LegacyProto || old.Has(FeatStats) {
		t.Errorf("a reply with no version = %+v, want legacy at level %d with no features", old.Version, LegacyProto)
	}
}

func TestThis_ListsEveryFeatureInTheTable(t *testing.T) {
	t.Parallel()
	v := This()
	if v.Proto != Proto || v.MinProto != MinProto {
		t.Errorf("This() = %+v", v)
	}
	seen := map[string]bool{}
	for _, f := range Features {
		if seen[f.Name] {
			t.Errorf("feature %s is in the table twice", f.Name)
		}
		seen[f.Name] = true
		if !v.Has(f.Name) {
			t.Errorf("This() lacks %s", f.Name)
		}
		if f.Since == "" || f.About == "" || f.Proto < 1 || f.Proto > Proto {
			t.Errorf("feature %+v is missing its release, words or level", f)
		}
	}
}

func TestLegacyShown_CapsAnswers_ShownFeatures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		caps     Caps
		answered bool
		has, not []string
	}{
		{"no caps answer", Caps{}, false, nil, []string{FeatStats, FeatLimits, FeatJobs}},
		{"caps answer", DockerCaps, true, []string{FeatStats, FeatLimits, FeatJobs, FeatEnvironments}, []string{FeatVolumeSizes, FeatForgetBuilds, FeatSizedVolumes}},
		{"caps with sized volumes", Caps{Engine: "kubernetes", SizedVolumes: true}, true, []string{FeatSizedVolumes, FeatTeams}, []string{FeatVolumeSizes}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := LegacyShown(tt.caps, tt.answered)
			for _, f := range tt.has {
				if !slices.Contains(got, f) {
					t.Errorf("shown %v lacks %s", got, f)
				}
			}
			for _, f := range tt.not {
				if slices.Contains(got, f) {
					t.Errorf("shown %v has %s", got, f)
				}
			}
		})
	}
}
