package mesh

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"displacer.sh/displacer/internal/tunnel"
)

func TestFileNodeTokens_Lifecycle_OneUseUntilForgotten(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	f := NewFileNodeTokens(filepath.Join(t.TempDir(), "node-tokens.json"))
	f.now = func() time.Time { return now }

	if _, err := f.Mint("vm", "laptop", now.Add(MaxNodeTokenTTL+time.Minute)); err == nil {
		t.Error("minted a token that outlasts a join credential")
	}
	if _, err := f.Mint("vm", "laptop", now); err == nil {
		t.Error("minted a token that's already expired")
	}
	tok, err := f.Mint("vm", "laptop", now.Add(time.Hour))
	if err != nil || tok == "" || f.Token("vm") != tok || f.Token("other") != "" {
		t.Fatalf("mint: %q %v; Token(vm) = %q", tok, err, f.Token("vm"))
	}
	if err := f.Revoke("vm", "stranger"); err == nil || f.Token("vm") == "" {
		t.Error("another node revoked the laptop's token")
	}
	if err := f.Spend("vm", tok); err != nil {
		t.Fatal(err)
	}
	if f.Token("vm") != "" {
		t.Error("a spent token still works")
	}
	if joined, _ := f.JoinedWithToken("vm"); !joined {
		t.Error("vm isn't marked as joined with a token")
	}
	if _, err := f.Mint("vm", "laptop", now.Add(time.Hour)); err == nil {
		t.Error("minted a second token for a name that already joined")
	}
	if err := f.Forget("vm"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Mint("vm", "laptop", now.Add(time.Hour)); err != nil {
		t.Errorf("a forgotten name can't be minted again: %v", err)
	}
	now = now.Add(2 * time.Hour)
	if f.Token("vm") != "" {
		t.Error("an expired token still works")
	}
}

// A node token registers only its name, only once. After that the node
// comes back by its certificate alone, including on the agent's own path,
// which gives the hub's fingerprint and keeps the spent token.
func TestMesh_NodeToken_OneNameOnceThenCertificate(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	hubID, err := tunnel.LoadOrCreateIdentity(filepath.Join(dir, "hub"))
	if err != nil {
		t.Fatal(err)
	}
	tokens := NewFileNodeTokens(filepath.Join(dir, "node-tokens.json"))
	hub := testNode{Mesh: New(ctx, Config{Name: "hub", Identity: hubID, Role: RoleHub, Token: "shared",
		Pins: NewFilePins(filepath.Join(dir, "pins.json")), NodeTokens: tokens, Loopback: true,
		Log: slog.New(slog.DiscardHandler)}), id: hubID}
	defer hub.Close()
	addr := hub.listen(t, ctx)
	tok, err := tokens.Mint("vm", "laptop", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	vmID, err := tunnel.LoadOrCreateIdentity(filepath.Join(dir, "vm"))
	if err != nil {
		t.Fatal(err)
	}
	strangerID, err := tunnel.LoadOrCreateIdentity(filepath.Join(dir, "stranger"))
	if err != nil {
		t.Fatal(err)
	}
	dial := func(id *tunnel.Identity, name, token string, optional bool) error {
		dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		p, err := tunnel.DialTCP(dctx, addr, tunnel.ClientConfig{Identity: id, Fingerprint: hubID.Fingerprint, Token: token,
			Node: name, ProofOptional: optional})
		if err == nil {
			_ = p.Close()
		}
		return err
	}

	if err := dial(strangerID, "other", tok, false); err == nil {
		t.Error("vm's token let another name register")
	}
	if err := dial(vmID, "vm", tok, false); err != nil {
		t.Fatalf("vm couldn't register with its token: %v", err)
	}
	if tokens.Token("vm") != "" {
		t.Error("the token wasn't spent")
	}
	if err := dial(strangerID, "vm", tok, true); err == nil {
		t.Error("the spent token let another certificate in as vm")
	}
	if err := dial(vmID, "vm", tok, false); err == nil {
		t.Error("the hub proved a token it spent")
	}
	if err := dial(vmID, "vm", tok, true); err != nil {
		t.Errorf("vm couldn't come back by its certificate: %v", err)
	}
	if err := dial(vmID, "vm", "", false); err != nil {
		t.Errorf("vm couldn't come back with no token: %v", err)
	}

	vm := testNode{Mesh: New(ctx, Config{Name: "vm", Identity: vmID, Role: RoleAgent, Handler: echo, Loopback: true,
		Log: slog.New(slog.DiscardHandler)}), id: vmID}
	defer vm.Close()
	if _, err := vm.JoinHub(ctx, HubSpec{Addr: addr, Token: tok, Fingerprint: hubID.Fingerprint, Name: "hub"}); err != nil {
		t.Fatal(err)
	}
	waitPath(t, vm, "hub", PathDirect)
}

// A member that joined with the shared token comes back by its pinned
// certificate after the hub restarts with the token revoked. A new node
// can't join with the revoked token.
func TestMesh_Hub_SharedTokenRotated_MembersComeBack(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	hubID, err := tunnel.LoadOrCreateIdentity(filepath.Join(dir, "hub"))
	if err != nil {
		t.Fatal(err)
	}
	pins := NewFilePins(filepath.Join(dir, "pins.json"))
	start := func(token string) (testNode, string) {
		h := testNode{Mesh: New(ctx, Config{Name: "hub", Identity: hubID, Role: RoleHub, Token: token, Pins: pins,
			Loopback: true, Log: slog.New(slog.DiscardHandler)}), id: hubID}
		return h, h.listen(t, ctx)
	}
	old, addr := start("old")
	laptopID, err := tunnel.LoadOrCreateIdentity(filepath.Join(dir, "laptop"))
	if err != nil {
		t.Fatal(err)
	}
	dial := func(addr, id string, ident *tunnel.Identity, token string) error {
		dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		p, err := tunnel.DialTCP(dctx, addr, tunnel.ClientConfig{Identity: ident, Fingerprint: hubID.Fingerprint, Token: token,
			Node: id, ProofOptional: true})
		if err == nil {
			_ = p.Close()
		}
		return err
	}
	if err := dial(addr, "laptop", laptopID, "old"); err != nil {
		t.Fatal(err)
	}
	old.Close()
	_, addr = start("")
	if err := dial(addr, "laptop", laptopID, "old"); err != nil {
		t.Errorf("a member couldn't come back once the shared token was revoked: %v", err)
	}
	newID, err := tunnel.LoadOrCreateIdentity(filepath.Join(dir, "new"))
	if err != nil {
		t.Fatal(err)
	}
	if err := dial(addr, "newcomer", newID, "old"); err == nil {
		t.Error("a new node joined with the revoked token")
	}
}
