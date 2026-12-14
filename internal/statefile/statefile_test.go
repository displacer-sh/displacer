package statefile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type doc struct {
	Name  string   `json:"name"`
	Items []string `json:"items,omitempty"`
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFormat_NoVersion_LoadsAsVersion1(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "f.json")
	write(t, p, `{"name":"a"}`)
	var d doc
	found, err := V1.Load(p, &d)
	if err != nil || !found || d.Name != "a" {
		t.Fatalf("found=%v err=%v d=%+v", found, err, d)
	}
}

func TestFormat_Missing_NotFound(t *testing.T) {
	t.Parallel()
	var d doc
	found, err := V1.Load(filepath.Join(t.TempDir(), "none.json"), &d)
	if err != nil || found {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestFormat_Save_StampsVersion(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "f.json")
	write(t, p, `{"name":"a"}`)
	if err := V1.Save(p, doc{Name: "b", Items: []string{"x"}}, 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), `"version": 1`) {
		t.Fatalf("no version in %s", b)
	}
	var d doc
	if _, err := V1.Load(p, &d); err != nil || d.Name != "b" || len(d.Items) != 1 {
		t.Fatalf("err=%v d=%+v", err, d)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

func TestFormat_EmptyObject_StillStamped(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "f.json")
	if err := V1.Save(p, struct{}{}, 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if v, err := V1.Version(b); err != nil || v != 1 || !strings.Contains(string(b), "version") {
		t.Fatalf("v=%d err=%v %s", v, err, b)
	}
}

func TestFormat_NewerVersion_RefusesWriteAndLeavesFile(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "f.json")
	orig := `{"version": 7, "name": "future", "extra": true}`
	write(t, p, orig)
	err := V1.Save(p, doc{Name: "mine"}, 0o600)
	var tn *TooNewError
	if !errors.As(err, &tn) || tn.Found != 7 || tn.Known != 1 {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "upgrade displacer") {
		t.Fatalf("message %q", err)
	}
	if b, _ := os.ReadFile(p); string(b) != orig {
		t.Fatalf("file changed: %s", b)
	}
	if _, err := V1.Load(p, &doc{}); !errors.As(err, &tn) {
		t.Fatalf("load err = %v", err)
	}
}

var v2 = Format{Current: 2, Steps: []Step{Wrap("items")}}

type wrapped struct {
	Items []string `json:"items"`
}

func TestFormat_BareArray_MigratesToObject(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "f.json")
	write(t, p, `["a","b"]`)
	var w wrapped
	if _, err := v2.Load(p, &w); err != nil || len(w.Items) != 2 {
		t.Fatalf("err=%v w=%+v", err, w)
	}
	if err := v2.Save(p, w, 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if got, _ := v2.Version(b); got != 2 {
		t.Fatalf("version %d in %s", got, b)
	}
	w = wrapped{}
	if _, err := v2.Load(p, &w); err != nil || len(w.Items) != 2 {
		t.Fatalf("reload err=%v w=%+v", err, w)
	}
}

func TestFormat_MigrationsRunInOrder(t *testing.T) {
	t.Parallel()
	var order []int
	f := Format{Current: 3, Steps: []Step{
		func(b []byte) ([]byte, error) { order = append(order, 1); return []byte(`{"name":"one"}`), nil },
		func(b []byte) ([]byte, error) { order = append(order, 2); return []byte(`{"name":"two"}`), nil },
	}}
	var d doc
	if err := f.Decode("p", []byte(`{"name":"zero"}`), &d); err != nil || d.Name != "two" {
		t.Fatalf("err=%v d=%+v", err, d)
	}
	if len(order) != 2 || order[0] != 1 || order[1] != 2 {
		t.Fatalf("order %v", order)
	}
	order = nil
	if err := f.Decode("p", []byte(`{"version": 2, "name":"zero"}`), &d); err != nil || len(order) != 1 || order[0] != 2 {
		t.Fatalf("from v2: err=%v order=%v", err, order)
	}
}

func TestFormat_StringMap_RoundTripsAndOldReaderStillParses(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "m.json")
	write(t, p, `{"a": "1"}`)
	m := map[string]string{}
	if _, err := StringMapV1.Load(p, &m); err != nil || m["a"] != "1" {
		t.Fatalf("err=%v m=%v", err, m)
	}
	m["b"] = "2"
	if err := StringMapV1.Save(p, m, 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	// An older build decodes straight into map[string]string.
	old := map[string]string{}
	if err := json.Unmarshal(b, &old); err != nil || old["a"] != "1" || old["b"] != "2" {
		t.Fatalf("old reader: err=%v m=%v", err, old)
	}
	got := map[string]string{}
	if _, err := StringMapV1.Load(p, &got); err != nil || len(got) != 2 {
		t.Fatalf("reload err=%v m=%v", err, got)
	}
	write(t, p, `{"$version": "4", "a": "1"}`)
	if err := StringMapV1.Save(p, m, 0o600); err == nil {
		t.Fatal("wrote over a newer file")
	}
}

func TestFormat_BadVersion_Errors(t *testing.T) {
	t.Parallel()
	for _, s := range []string{`{"version": "x"}`, `{"version": 0}`, `{"version": -2}`} {
		if err := V1.Decode("p", []byte(s), &doc{}); err == nil {
			t.Errorf("%s: no error", s)
		}
	}
}

func TestFormat_Encode_VersionIsTheFirstKeyAndOutputIsTidy(t *testing.T) {
	t.Parallel()
	got, err := V1.Encode(doc{Name: "b", Items: []string{"x"}})
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"version\": 1,\n  \"name\": \"b\",\n  \"items\": [\n    \"x\"\n  ]\n}\n"
	if string(got) != want {
		t.Fatalf("got %q want %q", got, want)
	}
	m, err := StringMapV1.Encode(map[string]string{"a": "1"})
	if err != nil || string(m) != "{\n  \"$version\": \"1\",\n  \"a\": \"1\"\n}\n" {
		t.Fatalf("string map: %q %v", m, err)
	}
}
