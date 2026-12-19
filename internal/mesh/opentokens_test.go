package mesh

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"displacer.sh/displacer/internal/tunnel"
)

// An open token lets any one free name register, once. It can't take a
// name a server's node token holds, or a name pinned to another
// certificate, and its node may mint like any member.
func TestMesh_OpenToken_AnyFreeNameOnce(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	hubID, err := tunnel.LoadOrCreateIdentity(filepath.Join(dir, "hub"))
	if err != nil {
		t.Fatal(err)
	}
	pins := NewFilePins(filepath.Join(dir, "pins.json"))
	if err := pins.Pin("taken", "someone-else"); err != nil {
		t.Fatal(err)
	}
	tokens := NewFileNodeTokens(filepath.Join(dir, "node-tokens.json"))
	hub := testNode{Mesh: New(ctx, Config{Name: "hub", Identity: hubID, Role: RoleHub, Token: "shared",
		Pins: pins, NodeTokens: tokens, Loopback: true, Log: slog.New(slog.DiscardHandler)}), id: hubID}
	defer hub.Close()
	addr := hub.listen(t, ctx)
	if _, err := tokens.Mint("gpu", "laptop", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	open, err := tokens.MintOpen("laptop", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	melID, err := tunnel.LoadOrCreateIdentity(filepath.Join(dir, "mel"))
	if err != nil {
		t.Fatal(err)
	}
	otherID, err := tunnel.LoadOrCreateIdentity(filepath.Join(dir, "other"))
	if err != nil {
		t.Fatal(err)
	}
	dial := func(id *tunnel.Identity, name, token string) error {
		dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		p, err := tunnel.DialTCP(dctx, addr, tunnel.ClientConfig{Identity: id, Fingerprint: hubID.Fingerprint,
			Token: token, Node: name})
		if err == nil {
			_ = p.Close()
		}
		return err
	}

	if err := dial(melID, "gpu", open); err == nil {
		t.Error("an open token took a name kept for a server on its way")
	}
	if err := dial(melID, "taken", open); err == nil {
		t.Error("an open token took a name pinned to another certificate")
	}
	if err := dial(melID, "mel-laptop", open); err != nil {
		t.Fatalf("an open token didn't register a free name: %v", err)
	}
	if err := dial(otherID, "other-laptop", open); err == nil {
		t.Error("an open token worked twice")
	}
	if joined, _ := tokens.JoinedWithToken("mel-laptop"); joined {
		t.Error("a laptop that joined with an open token is barred from minting, like a server")
	}
	if got := tokens.Tokens("anyone"); len(got) != 0 {
		t.Errorf("the spent open token is still offered: %d", len(got))
	}
}

func TestFileNodeTokens_MintOpen_BoundedAndExpires(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	f := NewFileNodeTokens(filepath.Join(t.TempDir(), "node-tokens.json"))
	f.now = func() time.Time { return now }
	if _, err := f.MintOpen("laptop", now.Add(MaxNodeTokenTTL+time.Minute)); err == nil {
		t.Error("minted an open token that outlasts a join credential")
	}
	tok, err := f.MintOpen("laptop", now.Add(time.Hour))
	if err != nil || tok == "" {
		t.Fatalf("mint: %q %v", tok, err)
	}
	if got := f.Tokens("x"); len(got) != 1 || got[0] != tok {
		t.Errorf("Tokens = %v", got)
	}
	now = now.Add(2 * time.Hour)
	if got := f.Tokens("x"); len(got) != 0 {
		t.Error("an expired open token still works")
	}
}
