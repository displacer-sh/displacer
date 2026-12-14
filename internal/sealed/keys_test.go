package sealed

import (
	"crypto/ecdh"
	"crypto/rand"
	"strings"
	"testing"

	"filippo.io/age"
)

// Our bech32 encoding must give the strings age itself gives for the same
// keys.
func TestNewIdentityNewRecipient_RandomKeys_MatchAgeEncoding(t *testing.T) {
	t.Parallel()
	for range 20 {
		k, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		id, err := newIdentity(k.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		r, err := newRecipient(k.PublicKey().Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if id.Recipient().String() != r.String() {
			t.Fatalf("identity's recipient %s != %s", id.Recipient(), r)
		}
		back, err := age.ParseX25519Identity(id.String())
		if err != nil || back.String() != id.String() {
			t.Fatalf("age does not round-trip our identity: %v", err)
		}
	}
}

// "a12uel5l" is one of BIP173's valid test vectors: hrp "a", no data.
func TestBech32Encode_BIP173Vector_Matches(t *testing.T) {
	t.Parallel()
	if got := bech32Encode("a", nil); got != "a12uel5l" {
		t.Fatalf("bech32Encode = %q, want a12uel5l", got)
	}
	if got := bech32Encode("abc", []byte{}); !strings.HasPrefix(got, "abc1") || len(got) != len("abc1")+6 {
		t.Fatalf("bech32Encode = %q, want abc1 and a 6-character checksum", got)
	}
}
