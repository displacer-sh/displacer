package release

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSuggest_Versions_KindAndNotes(t *testing.T) {
	notes := []Notes{
		{Version: "1.0", Items: []Note{{Title: "One"}}},
		{Version: "0.4", Items: []Note{{Title: "Four"}}},
		{Version: "0.3", Items: []Note{{Title: "Three"}}},
		{Version: "0.2", Items: []Note{{Title: "Two"}}},
	}
	tests := []struct {
		name, current, offered string
		kind                   string
		minors                 []string
	}{
		{"up to date", "0.4.0", "0.4.0", OfferNone, nil},
		{"newer here", "0.4.1", "0.4.0", OfferNone, nil},
		{"patch", "0.4.0", "0.4.2", OfferPatch, nil},
		{"one minor", "0.3.5", "0.4.1", OfferMinor, []string{"0.4"}},
		{"two minors", "0.2.0", "0.4.0", OfferMinor, []string{"0.4", "0.3"}},
		{"major", "0.4.0", "1.0.0", OfferMajor, []string{"1.0"}},
		{"dev build", "0.4.1-dev.3+gabc1234", "0.5.0", OfferNone, nil},
		{"pre-release offered", "0.4.0", "0.5.0-rc.1", OfferNone, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := Suggest(tt.current, Manifest{Version: tt.offered, Notes: notes})
			if o.Kind != tt.kind {
				t.Fatalf("kind = %q, want %q", o.Kind, tt.kind)
			}
			var got []string
			for _, n := range o.Notes {
				got = append(got, n.Version)
			}
			if !reflect.DeepEqual(got, tt.minors) {
				t.Errorf("notes = %v, want %v", got, tt.minors)
			}
			if tt.kind != OfferNone && o.Version != tt.offered {
				t.Errorf("version = %q, want %q", o.Version, tt.offered)
			}
		})
	}
}

func TestParseNotes_Markdown_ItemsAndParagraphs(t *testing.T) {
	md := "# displacer 0.4\n\nIntro that's skipped.\n\n## Machines move with you\nA laptop shifts a project\nto a server.\n\nIn one click.\n\n## Faster relays\nLess waiting.\n"
	n, err := ParseNotes("0.4", []byte(md))
	if err != nil {
		t.Fatal(err)
	}
	want := Notes{Version: "0.4", Items: []Note{
		{Title: "Machines move with you", Body: "A laptop shifts a project to a server.\n\nIn one click."},
		{Title: "Faster relays", Body: "Less waiting."},
	}}
	if !reflect.DeepEqual(n, want) {
		t.Errorf("got %+v\nwant %+v", n, want)
	}
}

func TestParseNotes_Bad_Refused(t *testing.T) {
	for name, tc := range map[string]struct{ minor, md string }{
		"no headline": {"0.4", "# 0.4\njust text\n"},
		"bad version": {"four", "## A\nb\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseNotes(tc.minor, []byte(tc.md)); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestLoadNotes_Dir_NewestFirstUpToRelease(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"0.2.md":    "## Two\nb\n",
		"0.10.md":   "## Ten\nb\n",
		"0.11.md":   "## Eleven, not out yet\nb\n",
		"README.md": "not notes",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	all, err := LoadNotes(dir, "0.10.1")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range all {
		got = append(got, n.Version)
	}
	if want := []string{"0.10", "0.2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
