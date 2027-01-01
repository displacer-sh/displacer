package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNotaryWait_Answers_AcceptedOrWhy(t *testing.T) {
	const ok, busy = "Accepted", "In Progress"
	tests := []struct {
		name    string
		answers map[string][]string // each submission's answers in turn, the last repeated
		want    string              // in the error; empty: accepted
	}{
		{"accepted at once", map[string][]string{"a": {ok}, "b": {ok}}, ""},
		{"accepted later", map[string][]string{"a": {ok}, "b": {busy, busy, ok}}, ""},
		{"a server error is tried again", map[string][]string{"a": {"503", ok}, "b": {ok}}, ""},
		{"rejected, with Apple's log", map[string][]string{"a": {ok}, "b": {busy, "Invalid"}}, "the binary is not signed"},
		{"a refused key", map[string][]string{"a": {"401"}, "b": {ok}}, "401"},
		{"never answered", map[string][]string{"a": {ok}, "b": {busy}}, "no answer from Apple on 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(fakeNotary(t, &key.PublicKey, tt.answers))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			n := &notary{api: srv.URL + "/", key: key, keyID: "KEY", issuer: "ISSUER", http: srv.Client(), every: time.Millisecond, out: io.Discard}
			err = n.wait(ctx, []submission{{"one", "a"}, {"two", "b"}})
			if tt.want == "" && err != nil {
				t.Fatalf("wait: %v", err)
			}
			if tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Fatalf("wait: %v, want %q in it", err, tt.want)
			}
		})
	}
}

// fakeNotary answers as Apple's service does, to requests signed with key.
func fakeNotary(t *testing.T, key *ecdsa.PublicKey, answers map[string][]string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /log", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the token went to the log's address")
		}
		_, _ = fmt.Fprint(w, "the binary is not signed")
	})
	mux.HandleFunc("GET /{id}/logs", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"data":{"attributes":{"developerLogUrl":"http://%s/log"}}}`, r.Host)
	})
	mux.HandleFunc("GET /{id}", func(w http.ResponseWriter, r *http.Request) {
		checkToken(t, key, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		id := r.PathValue("id")
		a := answers[id][0]
		if len(answers[id]) > 1 {
			answers[id] = answers[id][1:]
		}
		switch a {
		case "401":
			w.WriteHeader(http.StatusUnauthorized)
		case "503":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			_, _ = fmt.Fprintf(w, `{"data":{"id":%q,"attributes":{"status":%q}}}`, id, a)
		}
	})
	return mux
}

func checkToken(t *testing.T, key *ecdsa.PublicKey, tok string) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Errorf("token %q isn't a JWT", tok)
		return
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		t.Errorf("signature of %d bytes: %v", len(sig), err)
		return
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(key, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("the token's signature doesn't verify")
	}
	b, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var c struct {
		Iss, Aud string
		Iat, Exp int64
	}
	if err := json.Unmarshal(b, &c); err != nil || c.Iss != "ISSUER" || c.Aud != "appstoreconnect-v1" || c.Exp-c.Iat > 20*60 {
		t.Errorf("claims %s: %v", b, err)
	}
}

func TestReadSubmissions_File_NamesAndIDs(t *testing.T) {
	tests := []struct {
		name, body string
		want       int
	}{
		{"two", "one a\ntwo b\n", 2},
		{"empty", "\n", 0},
		{"no ID", "one\n", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "notary.txt")
			if err := os.WriteFile(p, []byte(tt.body), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := readSubmissions(p)
			if len(got) != tt.want || (err == nil) != (tt.want > 0) {
				t.Errorf("readSubmissions = %v, %v, want %d", got, err, tt.want)
			}
		})
	}
}
