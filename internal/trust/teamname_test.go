package trust

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyTeamName_Signers_OnlyAdminsRename(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		signer func(f *fixture) Key
		to     string
		want   error
	}{
		{"admin renames", func(f *fixture) Key { return f.admin }, "acme-labs", nil},
		{"root renames", func(f *fixture) Key { return f.root }, "Acme Labs", nil},
		{"member's device", func(f *fixture) Key { return f.memDev }, "acme-labs", ErrNotAllowed},
		{"owner's device without admin key", func(f *fixture) Key { return f.ownerDev }, "acme-labs", ErrNotAllowed},
		{"machine", func(f *fixture) Key { return f.mach }, "acme-labs", ErrNotAllowed},
		{"same name", func(f *fixture) Key { return f.admin }, "Acme", ErrInvalid},
		{"empty", func(f *fixture) Key { return f.admin }, "", ErrInvalid},
		{"too long", func(f *fixture) Key { return f.admin }, strings.Repeat("a", maxNameLen+1), ErrInvalid},
		{"unprintable", func(f *fixture) Key { return f.admin }, "acme\x00", ErrInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			err := f.try(c.signer(f), KindTeamName, TeamNameBody{Name: c.to})
			if !errors.Is(err, c.want) || (c.want != nil && err == nil) {
				t.Fatalf("Apply = %v, want %v", err, c.want)
			}
			want := c.to
			if c.want != nil {
				want = "Acme"
			}
			if got := f.s.TeamName(); got != want {
				t.Errorf("TeamName = %q, want %q", got, want)
			}
			if got := f.s.Clone().TeamName(); got != want {
				t.Errorf("Clone().TeamName = %q, want %q", got, want)
			}
			if got := f.s.FoundingName(); got != "Acme" {
				t.Errorf("FoundingName = %q, want Acme", got)
			}
		})
	}
}

func TestApplyTeamName_TwoRenames_LatestWinsFoundingStays(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.apply(f.admin, KindTeamName, TeamNameBody{Name: "acme-labs"})
	f.apply(f.root, KindTeamName, TeamNameBody{Name: "acme-co"})
	if got := f.s.TeamName(); got != "acme-co" {
		t.Errorf("TeamName = %q, want acme-co", got)
	}
	if got := f.s.Clone().FoundingName(); got != "Acme" {
		t.Errorf("Clone().FoundingName = %q, want Acme", got)
	}
	// Back to the first name is a change too.
	f.apply(f.admin, KindTeamName, TeamNameBody{Name: "Acme"})
	if got := f.s.TeamName(); got != "Acme" {
		t.Errorf("TeamName = %q, want Acme", got)
	}
}

func TestLoadLog_TeamNameRecord_ReadsBackRenamed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.apply(f.admin, KindTeamName, TeamNameBody{Name: "acme-labs"})
	path := filepath.Join(t.TempDir(), "log.jsonl")
	for _, r := range f.recs {
		if err := AppendLog(path, r); err != nil {
			t.Fatal(err)
		}
	}
	st, recs, err := LoadLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != len(f.recs) || st.TeamName() != "acme-labs" || st.FoundingName() != "Acme" {
		t.Fatalf("loaded %d records, name %q, founding %q", len(recs), st.TeamName(), st.FoundingName())
	}
}

func TestNamesReadable_MinBuild_FromTeamNameSince(t *testing.T) {
	t.Parallel()
	cases := []struct {
		minimum string
		want    bool
	}{
		{"", false},
		{"0.3.4", false},
		{"0.4.0-rc.1", false},
		{TeamNameSince, true},
		{"0.5.0", true},
	}
	for _, c := range cases {
		t.Run(c.minimum, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			if c.minimum != "" {
				f.apply(f.admin, KindMinBuild, MinBuildBody{Build: c.minimum})
			}
			if got := f.s.NamesReadable(); got != c.want {
				t.Errorf("NamesReadable with minimum %q = %v, want %v", c.minimum, got, c.want)
			}
		})
	}
}
