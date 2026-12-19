package trust

import (
	"encoding/json"
	"testing"
)

// TestMachineAdd_OptionalAddr_KeptAndUnknownSkipped checks that the
// address machine.add carries in its optional part reaches the state, and
// that an optional field this build doesn't know is skipped, not refused.
func TestMachineAdd_OptionalAddr_KeptAndUnknownSkipped(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.apply(f.admin, KindMachineAdd, MachineAddBody{Name: "gpu", Key: mustKey(t).Public(), TLS: fp("gpu"),
		Tags: []string{}, Optional: &MachineAddOptional{Addr: "gpu.lan:7443"}})
	key := mustKey(t).Public()
	raw := `{"name":"pg","key":` + string(mustJSON(t, key)) + `,"tls":"` + fp("pg") +
		`","tags":[],"optional":{"addr":"pg.lan:7443","later":"x"}}`
	if err := f.s.Apply(f.signRaw(f.admin, KindMachineAdd, raw)); err != nil {
		t.Fatalf("apply with an unknown optional field: %v", err)
	}
	for name, want := range map[string]string{"gpu": "gpu.lan:7443", "pg": "pg.lan:7443"} {
		if m, _ := f.s.Machine(name); m.Addr != want {
			t.Errorf("%s addr = %q, want %q", name, m.Addr, want)
		}
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
