package tunnel

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"

	"displacer.sh/displacer/internal/wire"
)

// proofLabel binds a proof to this protocol. Changing it stops every node
// on an older build proving its token, so every node is redeployed with it.
const proofLabel = "displacer-hello-v1"

// proof is side's ("client" or "server") proof that it knows token, bound
// to both certificates' fingerprints. The package doc says why.
func proof(token, side, clientFP, serverFP string) string {
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = fmt.Fprintf(mac, "%s\x00%s\x00%s\x00%s", proofLabel, side, clientFP, serverFP)
	return hex.EncodeToString(mac.Sum(nil))
}

// equalProof compares proofs in constant time. An empty proof never
// matches.
func equalProof(got, want string) bool {
	return got != "" && hmac.Equal([]byte(got), []byte(want))
}

// tokenShown reports whether a client's Hello shows it knows token: by
// proof, or, from an older client, the token itself.
func tokenShown(h wire.Hello, token, clientFP, serverFP string) bool {
	if token == "" {
		return false
	}
	if equalProof(h.Proof, proof(token, "client", clientFP, serverFP)) {
		return true
	}
	return h.Token != "" && subtle.ConstantTimeCompare([]byte(h.Token), []byte(token)) == 1
}

// MaxNameLen is the longest node name a handshake takes.
const MaxNameLen = 63

// ValidName reports whether s can be a node name: 1–63 letters, digits,
// '.', '_' or '-', starting with a letter or digit, as Docker names are
// (node names are part of container names).
func ValidName(s string) bool {
	if s == "" || len(s) > MaxNameLen {
		return false
	}
	for i, r := range s {
		alnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alnum && (i == 0 || r != '.' && r != '_' && r != '-') {
			return false
		}
	}
	return true
}
