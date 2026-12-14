package wire

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

// Each release saves what the wire looked like: one sample JSON line per
// message type and a schema.json (testdata/<release>/). The current code
// must read every saved release, and may only add to the newest one's
// schema. testdata/RELEASES lists the releases, oldest first.
//
// Save the current build's wire as a new release (a version, or any name):
//
//	go test ./internal/wire -run TestSamples_Update -update -release v0.3.0
var (
	update  = flag.Bool("update", false, "write the current wire's samples to testdata/<release>")
	release = flag.String("release", "", "the folder name for -update")
)

const rulesNote = `The wire's rule: fields are only added, never renamed, removed or
given a new type or meaning. Add a new field (optional, with omitempty) and keep
the old one for two releases.`

func releaseList(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "RELEASES"))
	if err != nil {
		t.Fatalf("no saved releases: %v\nsave one: go test ./internal/wire -run TestSamples_Update -update -release NAME", err)
	}
	return strings.Fields(string(b))
}

// TestSamples_Update writes testdata, so it doesn't run in parallel.
func TestSamples_Update(t *testing.T) {
	if !*update {
		t.Skip("run with -update -release NAME to save the current wire's samples")
	}
	if *release == "" || strings.ContainsAny(*release, `/\ `) {
		t.Fatal("-release NAME is needed, one word")
	}
	dir := filepath.Join("testdata", *release)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, typ := range registry() {
		line := append(marshalSample(t, typ), '\n')
		if err := os.WriteFile(filepath.Join(dir, name+".json"), line, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sb, err := json.MarshalIndent(currentSchema(t), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "schema.json"), append(sb, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	var rel []string
	if b, err := os.ReadFile(filepath.Join("testdata", "RELEASES")); err == nil {
		rel = strings.Fields(string(b))
	}
	if !slices.Contains(rel, *release) {
		rel = append(rel, *release)
	}
	if err := os.WriteFile(filepath.Join("testdata", "RELEASES"), []byte(strings.Join(rel, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func marshalSample(t *testing.T, typ reflect.Type) []byte {
	t.Helper()
	b, err := json.Marshal(sampleOf(typ).Interface())
	if err != nil {
		t.Fatalf("%s: %v", typ.Name(), err)
	}
	return b
}

// TestSamples_SavedReleases_StillDecode reads every saved release's samples
// with the current types and checks that nothing they carried is lost.
func TestSamples_SavedReleases_StillDecode(t *testing.T) {
	t.Parallel()
	types := registry()
	for _, rel := range releaseList(t) {
		files, err := filepath.Glob(filepath.Join("testdata", rel, "*.json"))
		if err != nil || len(files) == 0 {
			t.Fatalf("release %s has no samples", rel)
		}
		for _, f := range files {
			name := strings.TrimSuffix(filepath.Base(f), ".json")
			if name == "schema" {
				continue
			}
			t.Run(rel+"/"+name, func(t *testing.T) {
				typ, ok := types[name]
				if !ok {
					t.Fatalf("release %s sent %s and the current wire has no such type.\n%s", rel, name, rulesNote)
				}
				saved, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				if lost := lostInRoundTrip(t, typ, saved); len(lost) > 0 {
					t.Fatalf("release %s's %s loses data in the current code:\n  %s\n%s",
						rel, name, strings.Join(lost, "\n  "), rulesNote)
				}
			})
		}
	}
}

func TestSamples_CurrentWire_RoundTripsItself(t *testing.T) {
	t.Parallel()
	for name, typ := range registry() {
		t.Run(name, func(t *testing.T) {
			if lost := lostInRoundTrip(t, typ, marshalSample(t, typ)); len(lost) > 0 {
				t.Fatalf("%s does not survive its own encoding: %v", name, lost)
			}
		})
	}
}

// lostInRoundTrip decodes saved as typ, encodes it again, and lists every
// value in saved that the second encoding no longer has.
func lostInRoundTrip(t *testing.T, typ reflect.Type, saved []byte) []string {
	t.Helper()
	v := reflect.New(typ)
	if err := json.Unmarshal(saved, v.Interface()); err != nil {
		return []string{"does not decode: " + err.Error()}
	}
	again, err := json.Marshal(v.Interface())
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if err := json.Unmarshal(saved, &a); err != nil {
		t.Fatalf("saved sample is not JSON: %v", err)
	}
	if err := json.Unmarshal(again, &b); err != nil {
		t.Fatal(err)
	}
	return missingFrom(a, b, "")
}

// missingFrom lists what is in want and not, with the same value, in got.
// got may have more: a field added since is fine.
func missingFrom(want, got any, path string) []string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return []string{path + ": was an object, now " + fmt.Sprint(got)}
		}
		var out []string
		for _, k := range sortedKeys(w) {
			gv, ok := g[k]
			if !ok {
				out = append(out, path+"."+k+": dropped")
				continue
			}
			out = append(out, missingFrom(w[k], gv, path+"."+k)...)
		}
		return out
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return []string{fmt.Sprintf("%s: was %v, now %v", path, want, got)}
		}
		var out []string
		for i := range w {
			out = append(out, missingFrom(w[i], g[i], fmt.Sprintf("%s[%d]", path, i))...)
		}
		return out
	}
	if !reflect.DeepEqual(want, got) {
		return []string{fmt.Sprintf("%s: was %v, now %v", path, want, got)}
	}
	return nil
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// schemaProblems lists what cur lacks or changed against old. Anything cur
// adds is fine.
func schemaProblems(old, cur Schema) []string {
	var out []string
	for _, typ := range sortedTypeNames(old.Types) {
		fields := old.Types[typ]
		curFields, ok := cur.Types[typ]
		if !ok {
			out = append(out, typ+": the type is gone")
			continue
		}
		for _, name := range sortedStrKeys(fields) {
			now, ok := curFields[name]
			switch {
			case !ok:
				out = append(out, fmt.Sprintf("%s.%s: field removed or renamed", typ, name))
			case now != fields[name]:
				out = append(out, fmt.Sprintf("%s.%s: type changed from %s to %s", typ, name, fields[name], now))
			}
		}
	}
	for _, name := range sortedStrKeys(old.Consts) {
		now, ok := cur.Consts[name]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s: method or op constant removed", name))
		case now != old.Consts[name]:
			out = append(out, fmt.Sprintf("%s: changed from %q to %q", name, old.Consts[name], now))
		}
	}
	return out
}

func sortedTypeNames(m map[string]map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func sortedStrKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// TestWireRules_NewestRelease_OnlyAdded fails on a renamed, removed or
// retyped field, or a changed method name, since the newest saved release.
func TestWireRules_NewestRelease_OnlyAdded(t *testing.T) {
	t.Parallel()
	rels := releaseList(t)
	newest := rels[len(rels)-1]
	b, err := os.ReadFile(filepath.Join("testdata", newest, "schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var old Schema
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(&old); err != nil {
		t.Fatal(err)
	}
	if problems := schemaProblems(old, currentSchema(t)); len(problems) > 0 {
		t.Fatalf("the wire changed in a way release %s can't read:\n  %s\n%s",
			newest, strings.Join(problems, "\n  "), rulesNote)
	}
}

func TestSchemaProblems_Changes_Reported(t *testing.T) {
	t.Parallel()
	base := Schema{
		Types:  map[string]map[string]string{"A": {"x": "string", "y": "int"}},
		Consts: map[string]string{"MThing": "thing"},
	}
	tests := []struct {
		name string
		cur  Schema
		want int
	}{
		{"same", base, 0},
		{"field added", Schema{Types: map[string]map[string]string{"A": {"x": "string", "y": "int", "z": "bool"}, "B": {}}, Consts: map[string]string{"MThing": "thing", "MNew": "new"}}, 0},
		{"field removed", Schema{Types: map[string]map[string]string{"A": {"x": "string"}}, Consts: base.Consts}, 1},
		{"field retyped", Schema{Types: map[string]map[string]string{"A": {"x": "int", "y": "int"}}, Consts: base.Consts}, 1},
		{"type removed", Schema{Types: map[string]map[string]string{}, Consts: base.Consts}, 1},
		{"const renamed", Schema{Types: base.Types, Consts: map[string]string{"MThing": "other"}}, 1},
		{"const removed", Schema{Types: base.Types, Consts: map[string]string{}}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := schemaProblems(base, tt.cur); len(got) != tt.want {
				t.Fatalf("problems = %v, want %d", got, tt.want)
			}
		})
	}
}

func TestMissingFrom_Differences_Found(t *testing.T) {
	t.Parallel()
	var a, b any
	_ = json.Unmarshal([]byte(`{"a":1,"b":{"c":[1,2]},"d":"x"}`), &a)
	_ = json.Unmarshal([]byte(`{"a":1,"b":{"c":[1,3],"e":1}}`), &b)
	if got := missingFrom(a, b, ""); len(got) != 2 {
		t.Fatalf("got %v, want the changed element and the dropped d", got)
	}
}
