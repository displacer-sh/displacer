package mesh

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"displacer.sh/displacer/internal/statefile"
)

// NodeTokens are a hub's one-time tokens. The shared hub token lets a node
// register under any free name and never expires. A node token lets only
// its name register (a new server, `displacer machine new`), once, until
// it expires. An open token lets any one free name register once (a
// teammate's laptop, from their invite). After that the hub admits the
// node by the certificate its name is pinned to ([Pins]).
type NodeTokens interface {
	// Tokens are the unspent, unexpired tokens name may register with:
	// its own node token, if it has one, and every open token.
	Tokens(name string) []string
	// Spend marks token used: name registered with it.
	Spend(name, token string) error
}

// MaxNodeTokenTTL is the longest a node token lasts, as a join credential
// does.
const MaxNodeTokenTTL = 7 * 24 * time.Hour

// nodeToken is one name's token. A spent one keeps its entry without the
// token, to remember the name joined with one (such a node may not mint).
type nodeToken struct {
	Token   string    `json:"token,omitempty"`
	Expires time.Time `json:"expires"`
	// By is the node that asked for the token. Only it may revoke it.
	By    string `json:"by"`
	Spent bool   `json:"spent,omitempty"`
}

// nodeTokenDoc is the node tokens file: node tokens by node name, and
// open tokens by an ID of their own.
type nodeTokenDoc struct {
	Tokens map[string]nodeToken `json:"tokens"`
	Open   map[string]nodeToken `json:"open,omitempty"`
}

// FileNodeTokens keeps node tokens in a JSON file in the hub's state.
type FileNodeTokens struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
}

// NewFileNodeTokens keeps node tokens at path.
func NewFileNodeTokens(path string) *FileNodeTokens {
	return &FileNodeTokens{path: path, now: time.Now}
}

// Token is name's unspent, unexpired node token, or "".
func (f *FileNodeTokens) Token(name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, err := f.load()
	if err != nil {
		return ""
	}
	t := d.Tokens[name]
	if t.Spent || !f.now().Before(t.Expires) {
		return ""
	}
	return t.Token
}

// Tokens implements NodeTokens.
func (f *FileNodeTokens) Tokens(name string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, err := f.load()
	if err != nil {
		return nil
	}
	var out []string
	if t := d.Tokens[name]; !t.Spent && t.Token != "" {
		out = append(out, t.Token)
	}
	for _, t := range d.Open {
		out = append(out, t.Token)
	}
	return out
}

// Spend implements NodeTokens. A node token is kept as spent, so its
// name may not mint; an open token is dropped, and its node may mint
// like any member. An open token can't take a name a node token holds
// for a server on its way.
func (f *FileNodeTokens) Spend(name, token string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, err := f.load()
	if err != nil {
		return err
	}
	t, ok := d.Tokens[name]
	switch {
	case ok && !t.Spent && t.Token == token:
		t.Token, t.Spent = "", true
		d.Tokens[name] = t
		return f.save(d)
	case ok && !t.Spent:
		return fmt.Errorf("the name %s is kept for a server on its way; choose another", name)
	}
	for id, o := range d.Open {
		if o.Token == token {
			delete(d.Open, id)
			return f.save(d)
		}
	}
	return fmt.Errorf("no unspent token for %s", name)
}

// JoinedWithToken reports whether name registered with a node token. Such
// a node is a server made by `machine new`, and may not mint tokens.
func (f *FileNodeTokens) JoinedWithToken(name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, err := f.load()
	return d.Tokens[name].Spent, err
}

// Mint makes a token for name, good until expires, asked for by node by.
// It replaces an unspent one. A name that has registered isn't free:
// release it with `hub forget` first.
func (f *FileNodeTokens) Mint(name, by string, expires time.Time) (string, error) {
	now := f.now()
	if !expires.After(now) || expires.After(now.Add(MaxNodeTokenTTL)) {
		return "", fmt.Errorf("a node token lasts up to %s", MaxNodeTokenTTL)
	}
	tok, err := randomHex(24)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	d, err := f.load()
	if err != nil {
		return "", err
	}
	if d.Tokens[name].Spent {
		return "", fmt.Errorf("a node named %s already joined this hub with a token; run `displacer hub forget %s` on the hub to release the name", name, name)
	}
	d.Tokens[name] = nodeToken{Token: tok, Expires: expires.UTC(), By: by}
	return tok, f.save(d)
}

// MintOpen makes an open token, which any one free name may register
// with, good until expires, asked for by node by.
func (f *FileNodeTokens) MintOpen(by string, expires time.Time) (string, error) {
	now := f.now()
	if !expires.After(now) || expires.After(now.Add(MaxNodeTokenTTL)) {
		return "", fmt.Errorf("a node token lasts up to %s", MaxNodeTokenTTL)
	}
	tok, err := randomHex(24)
	if err != nil {
		return "", err
	}
	id, err := randomHex(8)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	d, err := f.load()
	if err != nil {
		return "", err
	}
	if d.Open == nil {
		d.Open = map[string]nodeToken{}
	}
	d.Open[id] = nodeToken{Token: tok, Expires: expires.UTC(), By: by}
	return tok, f.save(d)
}

// randomHex is n random bytes in hex.
func randomHex(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// Revoke drops name's unspent token. Asked for by a node other than the
// one that minted it, it refuses.
func (f *FileNodeTokens) Revoke(name, by string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, err := f.load()
	if err != nil {
		return err
	}
	t, ok := d.Tokens[name]
	if !ok || t.Spent {
		return nil
	}
	if t.By != by {
		return errors.New("only the node that asked for a token may revoke it")
	}
	delete(d.Tokens, name)
	return f.save(d)
}

// Forget drops everything about name, with `hub forget`.
func (f *FileNodeTokens) Forget(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, err := f.load()
	if err != nil {
		return err
	}
	if _, ok := d.Tokens[name]; !ok {
		return nil
	}
	delete(d.Tokens, name)
	return f.save(d)
}

// load reads the tokens, dropping unspent ones that expired; no file is
// none. f.mu is held.
func (f *FileNodeTokens) load() (nodeTokenDoc, error) {
	d := nodeTokenDoc{Tokens: map[string]nodeToken{}}
	if _, err := statefile.V1.Load(f.path, &d); err != nil {
		return d, err
	}
	if d.Tokens == nil {
		d.Tokens = map[string]nodeToken{}
	}
	now := f.now()
	for name, t := range d.Tokens {
		if !t.Spent && !now.Before(t.Expires) {
			delete(d.Tokens, name)
		}
	}
	for id, t := range d.Open {
		if !now.Before(t.Expires) {
			delete(d.Open, id)
		}
	}
	return d, nil
}

// save writes the tokens, readable only by this user. f.mu is held.
func (f *FileNodeTokens) save(d nodeTokenDoc) error {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return err
	}
	return statefile.V1.Save(f.path, d, 0o600)
}
