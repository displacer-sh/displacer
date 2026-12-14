package control

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/sealed"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// seal seals values for env at version to the admin key and the machine.
func (f *fixture) seal(env string, version uint64) (sealed.Envelope, []byte) {
	f.t.Helper()
	to := []sealed.Recipient{{ID: f.admin.ID(), Box: f.admin.Public().Box}, {ID: f.mach.ID(), Box: f.mach.Public().Box}}
	e, err := sealed.Seal(env, version, map[string]string{"API_KEY": "s3cret"}, to)
	if err != nil {
		f.t.Fatal(err)
	}
	raw, err := json.Marshal(e)
	if err != nil {
		f.t.Fatal(err)
	}
	return e, raw
}

// envSet appends the env.set record that names e.
func (f *fixture) envSet(e sealed.Envelope) {
	f.t.Helper()
	ids := slices.Clone(e.Recipients)
	f.add(fpOwner, f.admin, trust.KindEnvSet, trust.EnvSetBody{Name: e.Env, MachineTags: []string{"env:dev"}, Laptops: true,
		Recipients: ids, Version: e.Version, SHA256: e.Hash()})
}

func TestEnvPut_AgainstEnvSet_OnlyMatchingEnvelopeTaken(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	v1, raw1 := f.seal("dev", 1)
	put := func(caller string, version uint64, raw []byte) error {
		return f.as(caller).EnvPut(f.ctx, wire.CtlEnvPutParams{Team: f.team, Env: "dev", Version: version, Envelope: raw})
	}
	if err := put(fpOwner, 1, raw1); err == nil {
		t.Fatal("envelope taken before its env.set")
	}
	f.envSet(v1)

	_, otherCiphertext := f.seal("dev", 1)
	_, v2raw := f.seal("dev", 2)
	for name, tc := range map[string]struct {
		caller  string
		version uint64
		raw     []byte
	}{
		"hash differs":         {fpOwner, 1, otherCiphertext},
		"version differs":      {fpOwner, 2, v2raw},
		"params lie about it":  {fpOwner, 2, raw1},
		"member puts":          {fpMember, 1, raw1},
		"machine puts":         {fpMachine, 1, raw1},
		"not an envelope":      {fpOwner, 1, []byte(`{"nope":1}`)},
		"another environment":  {fpOwner, 1, mustSealRaw(t, f, "prod")},
		"empty envelope bytes": {fpOwner, 1, nil},
	} {
		if err := put(tc.caller, tc.version, tc.raw); err == nil {
			t.Errorf("%s: envelope taken", name)
		}
	}
	if err := put(fpOwner, 1, raw1); err != nil {
		t.Fatalf("put: %v", err)
	}

	for _, caller := range []string{fpMember, fpMachine} {
		got, err := f.as(caller).EnvGet(f.ctx, f.team, "dev")
		if err != nil || got.Version != 1 {
			t.Fatalf("get: %+v, %v", got, err)
		}
		var e sealed.Envelope
		if err := json.Unmarshal(got.Envelope, &e); err != nil || e.Hash() != v1.Hash() {
			t.Fatalf("envelope changed: %v", err)
		}
	}
	vals, err := sealed.Open(v1, f.mach.BoxPrivate())
	if err != nil || vals["API_KEY"] != "s3cret" {
		t.Fatalf("open: %v", err)
	}
	if _, err := f.as(fpNobody).EnvGet(f.ctx, f.team, "dev"); err == nil {
		t.Fatal("unknown caller read an envelope")
	}
	for _, e := range f.audited() {
		if strings.Contains(string(e.Detail), "s3cret") {
			t.Fatal("a value is in the audit log")
		}
	}
}

// mustSealRaw returns an envelope for env at version 1, marshaled.
func mustSealRaw(t *testing.T, f *fixture, env string) []byte {
	t.Helper()
	_, raw := f.seal(env, 1)
	return raw
}
