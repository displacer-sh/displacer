package sealed

import (
	"strings"
	"testing"
)

func TestHash_SameEnvelope_SameHash(t *testing.T) {
	t.Parallel()
	e := Envelope{Env: "dev", Version: 2, Recipients: []string{"a", "b"}, Data: []byte("cipher")}
	copied := Envelope{Env: "dev", Version: 2, Recipients: []string{"a", "b"}, Data: []byte("cipher")}
	if e.Hash() != copied.Hash() {
		t.Fatal("equal envelopes hash differently")
	}
	if len(e.Hash()) != 64 || strings.ToLower(e.Hash()) != e.Hash() {
		t.Fatalf("Hash = %q, want 64 lower-case hex digits", e.Hash())
	}
}

func TestHash_AnyFieldChanged_HashChanges(t *testing.T) {
	t.Parallel()
	base := Envelope{Env: "dev", Version: 2, Recipients: []string{"ab", "c"}, Data: []byte("cipher")}
	tests := []struct {
		name string
		e    Envelope
	}{
		{"env", Envelope{Env: "dev2", Version: 2, Recipients: []string{"ab", "c"}, Data: []byte("cipher")}},
		{"version", Envelope{Env: "dev", Version: 3, Recipients: []string{"ab", "c"}, Data: []byte("cipher")}},
		{"recipient split", Envelope{Env: "dev", Version: 2, Recipients: []string{"a", "b", "c"}, Data: []byte("cipher")}},
		{"recipient joined", Envelope{Env: "dev", Version: 2, Recipients: []string{"abc"}, Data: []byte("cipher")}},
		{"recipient order", Envelope{Env: "dev", Version: 2, Recipients: []string{"c", "ab"}, Data: []byte("cipher")}},
		{"no recipients", Envelope{Env: "dev", Version: 2, Data: []byte("cipher")}},
		{"data", Envelope{Env: "dev", Version: 2, Recipients: []string{"ab", "c"}, Data: []byte("ciphes")}},
		{"env into recipients", Envelope{Env: "de", Version: 2, Recipients: []string{"vab", "c"}, Data: []byte("cipher")}},
		{"recipient into data", Envelope{Env: "dev", Version: 2, Recipients: []string{"ab"}, Data: []byte("ccipher")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.e.Hash() == base.Hash() {
				t.Fatal("Hash did not change")
			}
		})
	}
}
