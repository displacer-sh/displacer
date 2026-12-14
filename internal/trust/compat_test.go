package trust

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The log and certificate in testdata were written by the code as of
// a009639, before schema versions and must-understand existed. Every
// later build must read them unchanged. They're signed, so they can't be
// edited: names in them, like the machine "mini", stay as they are.
const (
	oldLog     = "testdata/log-a009639.jsonl"
	oldCert    = "testdata/cert-a009639.json"
	oldLogHead = "a1df5e4d5f55a08b5ee9278a9b5ba10dc13d14bb9a518fd1ddda02048accc6f3"
)

// TestLoadLog_LogFromA009639_AppliesUnchanged also checks that each record,
// written back, is the same bytes as on disk.
func TestLoadLog_LogFromA009639_AppliesUnchanged(t *testing.T) {
	t.Parallel()
	st, recs, err := LoadLog(oldLog)
	if err != nil {
		t.Fatalf("LoadLog: %v", err)
	}
	if seq, hash := st.Head(); seq != 25 || hash != oldLogHead {
		t.Fatalf("head = %d %s, want 25 %s", seq, hash, oldLogHead)
	}
	if len(recs) != 25 {
		t.Fatalf("%d records, want 25", len(recs))
	}
	f, err := os.Open(oldLog)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for i := 0; sc.Scan(); i++ {
		out, err := json.Marshal(recs[i])
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out, sc.Bytes()) {
			t.Errorf("record %d changed when written back:\n%s\n%s", i+1, sc.Bytes(), out)
		}
	}
	if st.MinBuild() != "" {
		t.Errorf("MinBuild = %q, want none", st.MinBuild())
	}
	if _, ok := st.Env("dev"); ok {
		t.Error("env dev should be removed")
	}
	if m, ok := st.Machine("mini"); !ok || strings.Join(m.Tags, ",") != "env:dev,gpu" {
		t.Errorf("machine mini = %+v", m)
	}
}

func TestVerifyCert_CertFromA009639_Verifies(t *testing.T) {
	t.Parallel()
	st, _, err := LoadLog(oldLog)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(oldCert)
	if err != nil {
		t.Fatal(err)
	}
	var c Cert
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 2, 3, 30, 0, 0, time.UTC)
	sub, err := st.VerifyCert(c, fp("mem-dev"), now)
	if err != nil {
		t.Fatalf("VerifyCert: %v", err)
	}
	if sub.Role != RoleMember {
		t.Errorf("subject = %+v", sub)
	}
}

// signRaw signs a record whose body is exactly raw, as a later build
// might write it.
func (f *fixture) signRaw(k Key, kind, raw string) Record {
	f.t.Helper()
	r := f.sign(k, kind, json.RawMessage(raw))
	if string(r.Body) != raw {
		f.t.Fatalf("body %s, want %s", r.Body, raw)
	}
	return r
}

// TestApply_BodyAdditions_DecidedByMarking checks that an accepted body
// becomes the head as signed, optional parts and all, so the next record
// can follow it.
func TestApply_BodyAdditions_DecidedByMarking(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		kind string
		body string
		want error // nil: applies
	}{
		{"optional addition is skipped", KindPolicy, `{"document":"grants: []\n","optional":{"note":"x","later":[1,2]}}`, nil},
		{"empty optional", KindPolicy, `{"document":"x","optional":{}}`, nil},
		{"schema 1 named", KindPolicy, `{"document":"x","schema":1}`, nil},
		{"schema 1 and optional", KindMachineTags, `{"name":"devbox","optional":{"why":"gpu"},"schema":1,"tags":["gpu"]}`, nil},
		{"newer schema", KindPolicy, `{"document":"x","schema":2}`, ErrUpdate},
		{"unknown field", KindPolicy, `{"document":"x","grantsV2":[]}`, ErrUpdate},
		{"unknown field beside optional", KindPolicy, `{"document":"x","optional":{},"y":1}`, ErrUpdate},
		{"unknown kind", "policy.v2", `{"document":"x"}`, ErrUpdate},
		{"optional not an object", KindPolicy, `{"document":"x","optional":[1]}`, ErrInvalid},
		{"optional null", KindPolicy, `{"document":"x","optional":null}`, ErrInvalid},
		{"schema zero", KindPolicy, `{"document":"x","schema":0}`, ErrInvalid},
		{"schema not a number", KindPolicy, `{"document":"x","schema":"2"}`, ErrInvalid},
		{"body not an object", KindPolicy, `["document"]`, ErrInvalid},
		{"wrong type", KindPolicy, `{"document":7}`, ErrInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			r := f.signRaw(f.admin, c.kind, c.body)
			err := f.s.Apply(r)
			if c.want == nil {
				if err != nil {
					t.Fatalf("Apply = %v", err)
				}
				if seq, hash := f.s.Head(); seq != r.Seq || hash != r.Hash() {
					t.Fatalf("head %d %s", seq, hash)
				}
				f.apply(f.admin, KindPolicy, PolicyBody{Document: "after"})
				return
			}
			if !errors.Is(err, c.want) {
				t.Fatalf("Apply = %v, want %v", err, c.want)
			}
			if c.want == ErrUpdate && errors.Is(err, ErrInvalid) {
				t.Errorf("Apply = %v: needing an update isn't an invalid record", err)
			}
			if seq, _ := f.s.Head(); seq != r.Seq-1 {
				t.Errorf("head moved to %d", seq)
			}
		})
	}
}

func TestApply_OptionalAddition_KnownFieldsApply(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	r := f.signRaw(f.admin, KindPolicy, `{"document":"new doc","optional":{"note":"ignored"}}`)
	if err := f.s.Apply(r); err != nil {
		t.Fatal(err)
	}
	if got := string(f.s.Policy()); got != "new doc" {
		t.Errorf("policy = %q", got)
	}
}

func TestApply_UnknownKind_SignatureCheckedFirst(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		rec  func(f *fixture) Record
		want error
	}{
		{"bad signature", func(f *fixture) Record {
			r := f.signRaw(f.admin, "policy.v2", `{"a":1}`)
			r.Sig[0] ^= 1
			return r
		}, ErrSignature},
		{"stranger's key", func(f *fixture) Record {
			return f.signRaw(mustKey(f.t), "policy.v2", `{"a":1}`)
		}, ErrNotAllowed},
		{"tampered body", func(f *fixture) Record {
			r := f.signRaw(f.admin, KindPolicy, `{"document":"x","schema":2}`)
			r.Body = json.RawMessage(`{"document":"x","schema":3}`)
			return r
		}, ErrSignature},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			err := f.s.Apply(c.rec(f))
			if !errors.Is(err, c.want) || errors.Is(err, ErrUpdate) {
				t.Fatalf("Apply = %v, want %v", err, c.want)
			}
		})
	}
}

func TestApply_TeamRecordFromLaterBuild_NeedsUpdate(t *testing.T) {
	t.Parallel()
	root := mustKey(t)
	body, err := json.Marshal(map[string]any{"name": "Acme", "root": root.Public(), "schema": 2})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Sign(root, "team-1", 1, "", KindTeam, json.RawMessage(body), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := NewState().Apply(r); !errors.Is(err, ErrUpdate) {
		t.Fatalf("Apply = %v, want ErrUpdate", err)
	}
	r.Sig[0] ^= 1
	if err := NewState().Apply(r); !errors.Is(err, ErrSignature) {
		t.Fatalf("Apply with a bad signature = %v, want ErrSignature", err)
	}
}

// futureLog writes the fixture's log, then a record of a kind this build
// doesn't know, then one more record after it.
func futureLog(t *testing.T) (path string, f *fixture, future Record) {
	t.Helper()
	f = newFixture(t)
	path = filepath.Join(t.TempDir(), "log.jsonl")
	for _, r := range f.recs {
		if err := AppendLog(path, r); err != nil {
			t.Fatal(err)
		}
	}
	future = f.signRaw(f.admin, "grant.v2", `{"who":"everyone"}`)
	after, err := Sign(f.admin, "team-1", future.Seq+1, future.Hash(), KindPolicy, PolicyBody{Document: "y"}, f.now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []Record{future, after} {
		if err := AppendLog(path, r); err != nil {
			t.Fatal(err)
		}
	}
	return path, f, future
}

func TestLoadLog_RecordFromLaterBuild_StopsAndKeepsPrefix(t *testing.T) {
	t.Parallel()
	path, f, future := futureLog(t)
	st, recs, err := LoadLog(path)
	if !errors.Is(err, ErrUpdate) {
		t.Fatalf("LoadLog = %v, want ErrUpdate", err)
	}
	var ue *UpdateError
	if !errors.As(err, &ue) || ue.Seq != future.Seq || ue.Kind != "grant.v2" {
		t.Fatalf("error = %v, want one naming record %d", err, future.Seq)
	}
	if !strings.Contains(err.Error(), "update displacer to read this team's log") {
		t.Errorf("error = %q", err)
	}
	if st == nil || len(recs) != len(f.recs) {
		t.Fatalf("kept %d records, want %d", len(recs), len(f.recs))
	}
	if seq, hash := st.Head(); seq != future.Seq-1 || hash != f.recs[len(f.recs)-1].Hash() {
		t.Errorf("head = %d, want %d", seq, future.Seq-1)
	}
	if string(st.Policy()) != "grants: []\n" {
		t.Errorf("policy = %q: applied past the stop", st.Policy())
	}
}
