package trust

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadOrCreateKey_NewThenReload_SameKey(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "keys", "trust.key")
	k1, err := LoadOrCreateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode = %04o, want 0600", info.Mode().Perm())
	}
	k2, err := LoadOrCreateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if !k1.Public().Equal(k2.Public()) || string(k1.BoxPrivate()) != string(k2.BoxPrivate()) {
		t.Fatal("reloaded key differs")
	}
	msg := []byte("hello")
	if !k2.Public().Verify(msg, k1.Sign(msg)) {
		t.Fatal("reloaded key does not verify the original's signature")
	}
}

func TestLoadOrCreateKey_BadFiles_Refused(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(t *testing.T, path string)
	}{
		{"group readable", func(t *testing.T, path string) {
			if _, err := LoadOrCreateKey(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0o640); err != nil {
				t.Fatal(err)
			}
		}},
		{"world readable", func(t *testing.T, path string) {
			if _, err := LoadOrCreateKey(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0o604); err != nil {
				t.Fatal(err)
			}
		}},
		{"garbage", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("not a key"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"symlink", func(t *testing.T, path string) {
			target := path + ".real"
			if _, err := LoadOrCreateKey(target); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "trust.key")
			c.setup(t, path)
			if _, err := LoadOrCreateKey(path); err == nil {
				t.Fatal("LoadOrCreateKey accepted a bad key file")
			}
		})
	}
}

func TestKeyString_AnyVerb_ShowsIDNotSecret(t *testing.T) {
	t.Parallel()
	k := mustKey(t)
	for _, s := range []string{k.String(), fmt.Sprintf("%v", k), fmt.Sprintf("%+v", k), fmt.Sprintf("%#v", k)} {
		if !strings.Contains(s, k.ID()) || strings.Contains(s, fmt.Sprintf("%x", k.BoxPrivate())) {
			t.Fatalf("formatted key %q leaks or lacks the ID", s)
		}
	}
}

func TestPublicKeyID_NewKey_32Hex(t *testing.T) {
	t.Parallel()
	if id := mustKey(t).Public().ID(); !ValidID(id) {
		t.Fatalf("ID %q is not 32 hex digits", id)
	}
}

// TestWords_Keys_SixStableDistinct also checks that changing only the box
// key changes the words.
func TestWords_Keys_SixStableDistinct(t *testing.T) {
	t.Parallel()
	a, b := mustKey(t).Public(), mustKey(t).Public()
	wa := Words(a)
	if len(wa) != WordCount {
		t.Fatalf("got %d words, want %d", len(wa), WordCount)
	}
	if !slices.Equal(wa, Words(a)) {
		t.Fatal("words are not stable for one key")
	}
	if slices.Equal(wa, Words(b)) {
		t.Fatal("two keys gave the same words")
	}
	c := a.clone()
	c.Box = b.Box
	if slices.Equal(wa, Words(c)) {
		t.Fatal("words ignore the box key")
	}
}

func TestPublicKeyValidate_Malformed_Refused(t *testing.T) {
	t.Parallel()
	good := mustKey(t).Public()
	cases := []struct {
		name string
		key  PublicKey
	}{
		{"empty", PublicKey{}},
		{"short sign", PublicKey{Sign: good.Sign[:31], Box: good.Box}},
		{"short box", PublicKey{Sign: good.Sign, Box: good.Box[:31]}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if err := c.key.Validate(); err == nil {
				t.Fatal("Validate accepted a malformed key")
			}
		})
	}
}

func TestValidIdentity_Inputs_LowercaseEmailOrGithub(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"a@b.dev":       true,
		"github:mel":    true,
		"A@b.dev":       false,
		"github:":       false,
		"no-at-sign":    false,
		"a@b":           false,
		"github:Mel":    false,
		"a b@c.dev":     false,
		"x@y.dev\nnext": false,
	}
	for in, want := range cases {
		if got := ValidIdentity(in); got != want {
			t.Errorf("ValidIdentity(%q) = %v, want %v", in, got, want)
		}
	}
}
