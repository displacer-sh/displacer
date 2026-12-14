package sealed

import (
	"crypto/ecdh"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

type key struct {
	id   string
	priv []byte
	pub  []byte
}

func newKey(t *testing.T, id string) key {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key{id: id, priv: k.Bytes(), pub: k.PublicKey().Bytes()}
}

func recipientsOf(keys ...key) []Recipient {
	out := make([]Recipient, len(keys))
	for i, k := range keys {
		out[i] = Recipient{ID: k.id, Box: k.pub}
	}
	return out
}

var testValues = map[string]string{
	"STRIPE_KEY":   "sk_test_abc123",
	"DATABASE_URL": "postgres://u:p@db/x",
	"_EMPTY":       "",
}

// The keys are made with IDs in reverse order, to see Seal sort them.
func TestSealOpen_Recipients_RoundTrip(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 2, 7} {
		t.Run(fmt.Sprintf("%d recipients", n), func(t *testing.T) {
			t.Parallel()
			keys := make([]key, n)
			for i := range keys {
				keys[i] = newKey(t, fmt.Sprintf("dev-%02d", n-i))
			}
			e, err := Seal("dev", 3, testValues, recipientsOf(keys...))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.IsSorted(e.Recipients) || len(e.Recipients) != n {
				t.Fatalf("Recipients = %v, want %d sorted IDs", e.Recipients, n)
			}
			if e.Env != "dev" || e.Version != 3 {
				t.Fatalf("Env, Version = %q, %d", e.Env, e.Version)
			}
			for _, k := range keys {
				got, err := Open(e, k.priv)
				if err != nil {
					t.Fatalf("Open as %s: %v", k.id, err)
				}
				if !maps.Equal(got, testValues) {
					t.Fatalf("Open as %s = %v, want %v", k.id, got, testValues)
				}
			}
		})
	}
}

func TestSealOpen_EmptyValues_RoundTrip(t *testing.T) {
	t.Parallel()
	k := newKey(t, "a")
	e, err := Seal("dev", 1, nil, recipientsOf(k))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Open(e, k.priv)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("Open = %v, %v; want an empty map", got, err)
	}
}

func TestSealOpen_OneMiBValue_RoundTrip(t *testing.T) {
	t.Parallel()
	k := newKey(t, "a")
	big := strings.Repeat("x", 1<<20)
	e, err := Seal("dev", 1, map[string]string{"BIG": big}, recipientsOf(k))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Open(e, k.priv)
	if err != nil {
		t.Fatal(err)
	}
	if got["BIG"] != big {
		t.Fatalf("BIG has %d bytes, want %d", len(got["BIG"]), len(big))
	}
}

func TestOpen_NotRecipient_ErrNotRecipient(t *testing.T) {
	t.Parallel()
	a, b, outsider := newKey(t, "a"), newKey(t, "b"), newKey(t, "c")
	e, err := Seal("dev", 1, testValues, recipientsOf(a, b))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Open(e, outsider.priv)
	if !errors.Is(err, ErrNotRecipient) {
		t.Fatalf("Open = %v, want ErrNotRecipient", err)
	}
	assertNoValues(t, err.Error())
}

func TestOpen_BadKeyLength_Error(t *testing.T) {
	t.Parallel()
	a := newKey(t, "a")
	e, err := Seal("dev", 1, testValues, recipientsOf(a))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(e, a.priv[:31]); err == nil {
		t.Fatal("Open with a 31-byte key succeeded")
	}
}

// Tampering with Data is caught by age (header MAC, payload AEAD), so Open
// fails. Env, Version and Recipients are not part of age's format; Open
// catches them by comparing with the copy sealed in the plaintext, and
// Hash changes, so a signed env.set no longer matches either way.
func TestOpen_Tampered_DetectedByOpenAndHash(t *testing.T) {
	t.Parallel()
	a, b := newKey(t, "a"), newKey(t, "b")
	e, err := Seal("dev", 5, testValues, recipientsOf(a, b))
	if err != nil {
		t.Fatal(err)
	}
	other, err := Seal("dev", 4, testValues, recipientsOf(a, b))
	if err != nil {
		t.Fatal(err)
	}
	flip := func(i int) func(*Envelope) {
		return func(e *Envelope) {
			e.Data = slices.Clone(e.Data)
			e.Data[i] ^= 1
		}
	}
	tests := []struct {
		name   string
		tamper func(*Envelope)
		want   error // nil: any error
	}{
		{"data header", flip(40), nil},
		{"data payload", flip(len(e.Data) - 20), nil},
		{"data truncated", func(e *Envelope) { e.Data = e.Data[:len(e.Data)-1] }, nil},
		{"data from an older version", func(e *Envelope) { e.Data = other.Data }, ErrMismatch},
		{"version", func(e *Envelope) { e.Version = 6 }, ErrMismatch},
		{"env", func(e *Envelope) { e.Env = "prod" }, ErrMismatch},
		{"recipient dropped", func(e *Envelope) { e.Recipients = []string{"a"} }, ErrMismatch},
		{"recipient added", func(e *Envelope) { e.Recipients = []string{"a", "b", "c"} }, ErrMismatch},
		{"recipient renamed", func(e *Envelope) { e.Recipients = []string{"a", "x"} }, ErrMismatch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bad := e
			bad.Recipients = slices.Clone(e.Recipients)
			tt.tamper(&bad)
			if bad.Hash() == e.Hash() {
				t.Error("Hash did not change")
			}
			_, err := Open(bad, a.priv)
			if err == nil {
				t.Fatal("Open succeeded")
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("Open = %v, want %v", err, tt.want)
			}
			assertNoValues(t, err.Error())
		})
	}
}

func TestSeal_Invalid_Refused(t *testing.T) {
	t.Parallel()
	a, b := newKey(t, "a"), newKey(t, "b")
	ok := recipientsOf(a, b)
	tests := []struct {
		name   string
		env    string
		values map[string]string
		to     []Recipient
	}{
		{"no recipients", "dev", testValues, nil},
		{"empty recipients", "dev", testValues, []Recipient{}},
		{"duplicate ID", "dev", testValues, []Recipient{{ID: "a", Box: a.pub}, {ID: "a", Box: b.pub}}},
		{"empty ID", "dev", testValues, []Recipient{{ID: "", Box: a.pub}}},
		{"short key", "dev", testValues, []Recipient{{ID: "a", Box: a.pub[:31]}}},
		{"long key", "dev", testValues, []Recipient{{ID: "a", Box: append(slices.Clone(a.pub), 0)}}},
		{"nil key", "dev", testValues, []Recipient{{ID: "a"}}},
		{"empty env", "", testValues, ok},
		{"empty name", "dev", map[string]string{"": "v"}, ok},
		{"name starts with digit", "dev", map[string]string{"1A": "v"}, ok},
		{"name with dash", "dev", map[string]string{"A-B": "v"}, ok},
		{"name with space", "dev", map[string]string{"A B": "v"}, ok},
		{"name with equals", "dev", map[string]string{"A=B": "v"}, ok},
		{"non-ASCII name", "dev", map[string]string{"CLÉ": "v"}, ok},
		{"NUL in value", "dev", map[string]string{"A": "sk_live\x00secret"}, ok},
		{"invalid UTF-8 value", "dev", map[string]string{"A": "sk_live\xffsecret"}, ok},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Seal(tt.env, 1, tt.values, tt.to)
			if err == nil {
				t.Fatal("Seal succeeded")
			}
			if strings.Contains(err.Error(), "sk_live") {
				t.Fatalf("error %q contains the value", err)
			}
			assertNoValues(t, err.Error())
		})
	}
}

func TestIsEnvName_Valid_Accepted(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"A", "_", "a", "_A1", "PATH", "x9_y"} {
		if !isEnvName(s) {
			t.Errorf("isEnvName(%q) = false", s)
		}
	}
}

func TestNames_Values_SortedNamesOnly(t *testing.T) {
	t.Parallel()
	got := Names(testValues)
	want := []string{"DATABASE_URL", "STRIPE_KEY", "_EMPTY"}
	if !slices.Equal(got, want) {
		t.Fatalf("Names = %v, want %v", got, want)
	}
	assertNoValues(t, strings.Join(got, "\n"))
}

func TestMarshalPayload_SameInput_SameBytes(t *testing.T) {
	t.Parallel()
	p := payload{Env: "dev", Version: 1, Recipients: []string{"a"}, Values: testValues}
	first, err := marshalPayload(p)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		again, _ := marshalPayload(payload{Env: "dev", Version: 1, Recipients: []string{"a"}, Values: maps.Clone(testValues)})
		if string(again) != string(first) {
			t.Fatalf("encoding differs:\n%s\n%s", first, again)
		}
	}
	if !strings.Contains(string(first), `"DATABASE_URL":"postgres://u:p@db/x","STRIPE_KEY"`) {
		t.Fatalf("keys not sorted: %s", first)
	}
}

// assertNoValues fails if s contains any test value.
func assertNoValues(t *testing.T, s string) {
	t.Helper()
	for _, v := range testValues {
		if v != "" && strings.Contains(s, v) {
			t.Fatalf("%q contains a value", s)
		}
	}
}
