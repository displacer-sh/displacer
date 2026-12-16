// Package dynamodb is the DynamoDB Local engine (amazon/dynamodb-local): a
// worktree gets its own access key.
//
// DynamoDB has no databases, but DynamoDB Local keeps a separate SQLite
// database per access key and region (<dbPath>/<key>_<region>.db) unless it
// runs with -sharedDb. So a store is an access key, the base's is the key
// its clients use, and a worktree's forked services get AWS_ACCESS_KEY_ID
// rewritten to their own. The app changes nothing: the endpoint stays the
// same and DynamoDB Local checks no secret or signature.
//
// A store's name and its ref are the same: the access key.
//
// The server has to keep its databases on disk: run it with -dbPath and
// without -inMemory (the image's default) or -sharedDb. Wait refuses
// otherwise, with an error wrapping datastore.ErrUnsuitable.
//
// Defaults reads the base's key from the clients' AWS_ACCESS_KEY_ID, the
// secret from their AWS_SECRET_ACCESS_KEY (as Password) and the region
// from their AWS_REGION or AWS_DEFAULT_REGION. HostEnv gives a dev server
// on the host all four with the endpoint, since the AWS SDKs won't sign a
// request without a secret and a region, and would otherwise fall back to
// the person's own credentials and reach a different key. One option:
//
//	region   the region HostEnv names (default the clients', else us-east-1)
//
// The Admin runs admin.py with the image's python3. DynamoDB Local opens a
// key's file on first use and never closes it, and its writes fail rather
// than wait when another process holds a SQLite lock. So a copy reads the
// base's file without locking it, retrying until a copy saw no commit; a
// dropped key the server still holds is emptied through the API and marked
// dropped rather than unlinked, and its file goes once the server restarts.
package dynamodb

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/datastore"
)

// MaxKey is the longest access key OverlayName makes: AWS's limit on an
// access key ID.
const MaxKey = 128

// infix sits between the base's key and the instance in a worktree's key.
// DynamoDB Local takes only letters and digits in a key.
const infix = "wt"

// Port is DynamoDB Local's default port.
const Port = 8000

// region is what HostEnv says when nothing else does.
const region = "us-east-1"

// Engine is DynamoDB Local.
type Engine struct{}

// Info implements datastore.Engine.
func (Engine) Info() datastore.Info {
	return datastore.Info{
		Name: "dynamodb", Title: "DynamoDB Local", Kind: datastore.KindDocument,
		Images: []string{"amazon/dynamodb-local"},
		Port:   Port, Unit: "access key",
		Modes: []string{datastore.ModeCopy, datastore.ModeFresh},
		Env:   []string{"AWS_ACCESS_KEY_ID"},
	}
}

// Defaults takes the base's key from the clients' AWS_ACCESS_KEY_ID, else
// the server's own (where DynamoDB Local ignores it), and the secret and
// region the clients use, for HostEnv.
func (Engine) Defaults(server, clients datastore.Env) datastore.Config {
	c := datastore.Config{Name: clients("AWS_ACCESS_KEY_ID"), Password: clients("AWS_SECRET_ACCESS_KEY")}
	if c.Name == "" {
		c.Name = server("AWS_ACCESS_KEY_ID")
	}
	r := clients("AWS_REGION")
	if r == "" {
		r = clients("AWS_DEFAULT_REGION")
	}
	if r != "" {
		c.Options = map[string]string{"region": r}
	}
	return c
}

// OverlayName is the base's key, "wt", the instance's letters and digits
// lowercased, and 8 hex digits of a hash of the instance, which keeps
// "feat-x" and "featx" apart. It is cut to MaxKey bytes before the hash.
func (Engine) OverlayName(base, instance string) string {
	sum := sha256.Sum256([]byte(instance))
	h := hex.EncodeToString(sum[:])[:8]
	n := base + infix + alnum(instance)
	if len(n)+len(h) > MaxKey {
		n = n[:max(MaxKey-len(h), 0)]
	}
	return n + h
}

// Owns reports whether name is base, "wt", lowercase letters and digits
// ending in 8 hex digits, within MaxKey bytes.
func (Engine) Owns(base, name string) bool {
	rest, ok := strings.CutPrefix(name, base+infix)
	if !ok || len(rest) < 8 || len(name) > MaxKey {
		return false
	}
	for i := range len(rest) {
		c := rest[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
		if i >= len(rest)-8 && c > 'f' {
			return false
		}
	}
	return true
}

// Rewrite rewrites nothing: an access key appears in a client's
// environment only as itself, which callers handle.
func (Engine) Rewrite(value, _, _ string) (string, bool) { return value, false }

// HostEnv points the AWS SDKs at localhost:port as key ref. DynamoDB
// Local checks no secret, but the SDKs need one and a region to sign.
func (Engine) HostEnv(c datastore.Config, port int, ref string) []string {
	secret, r := c.Password, c.Options["region"]
	if secret == "" {
		secret = "local"
	}
	if r == "" {
		r = region
	}
	return []string{
		"AWS_ENDPOINT_URL_DYNAMODB=http://localhost:" + strconv.Itoa(port),
		"AWS_ACCESS_KEY_ID=" + ref,
		"AWS_SECRET_ACCESS_KEY=" + secret,
		"AWS_REGION=" + r,
	}
}

// alnum is s lowercased with everything but letters and digits left out.
func alnum(s string) string {
	var b strings.Builder
	for _, c := range []byte(strings.ToLower(s)) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteByte(c)
		}
	}
	return b.String()
}
