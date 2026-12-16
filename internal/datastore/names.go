package datastore

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Safe lowercases s and turns anything but letters and digits into sep's
// first byte, or into underscores when sep is "". Underscores stay when
// that is the separator.
func Safe(s, sep string) string {
	r := byte('_')
	if sep != "" {
		r = sep[0]
	}
	b := []byte(strings.ToLower(s))
	for i, c := range b {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != r {
			b[i] = r
		}
	}
	return string(b)
}

// Fit cuts n to max bytes, keeping it unique by replacing the tail with
// sep and 8 hex digits of a hash of the whole name.
func Fit(n string, max int, sep string) string {
	if len(n) <= max {
		return n
	}
	sum := sha256.Sum256([]byte(n))
	h := hex.EncodeToString(sum[:])[:8]
	return n[:max-len(h)-len(sep)] + sep + h
}

// Joined is the usual overlay name: base, sep twice, and the instance made
// Safe with sep, fitted to max bytes. "app" and "feat-x" with "_" make
// "app__feat_x".
func Joined(base, instance, sep string, max int) string {
	return Fit(base+sep+sep+Safe(instance, sep), max, sep)
}

// OwnsJoined is Owns for names made by Joined: base, sep twice, then a
// suffix Safe could have made that starts with a letter or digit, within
// max bytes. Names with "_kept_" (or sep kept sep) are kept aside by a
// move and never owned.
func OwnsJoined(base, name, sep string, max int) bool {
	rest, ok := strings.CutPrefix(name, base+sep+sep)
	if !ok || rest == "" || len(name) > max {
		return false
	}
	if c := rest[0]; (c < 'a' || c > 'z') && (c < '0' || c > '9') {
		return false
	}
	return Safe(rest, sep) == rest && !strings.Contains(rest, sep+"kept"+sep)
}

// Orphans picks, from the stores on a server whose base store is base,
// those e owns that belong to no instance in live, sorted.
func Orphans(e Engine, base string, existing, live []string) []string {
	keep := map[string]bool{base: true}
	for _, inst := range live {
		keep[e.OverlayName(base, inst)] = true
	}
	var out []string
	for _, n := range existing {
		if !keep[n] && e.Owns(base, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// RewriteURLPath is Rewrite for URLs that name the store as their first
// path segment ("mysql://u@db:3306/app?x=1"): a URL with one of schemes
// whose first segment is from gets to there instead.
func RewriteURLPath(value string, schemes []string, from, to string) (string, bool) {
	u, err := url.Parse(value)
	if err != nil || !slices.Contains(schemes, strings.ToLower(u.Scheme)) {
		return value, false
	}
	path := strings.TrimPrefix(u.Path, "/")
	first, rest, _ := strings.Cut(path, "/")
	if first != from {
		return value, false
	}
	u.Path = "/" + to
	if rest != "" {
		u.Path += "/" + rest
	}
	u.RawPath = ""
	return u.String(), true
}

// LocalURL is scheme://user:password@localhost:port/name, leaving out the
// password, or the user too, when empty.
func LocalURL(scheme string, c Config, port int, name string) string {
	u := url.URL{Scheme: scheme, Host: "localhost:" + strconv.Itoa(port), Path: "/" + name}
	switch {
	case c.User != "" && c.Password != "":
		u.User = url.UserPassword(c.User, c.Password)
	case c.User != "":
		u.User = url.User(c.User)
	}
	return u.String()
}

// ImageRepo is ref without registry, tag or digest, and "library/" taken
// off: "docker.io/library/mysql:8" is "mysql", "bitnami/redis:7" is
// "bitnami/redis".
func ImageRepo(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	if first, rest, ok := strings.Cut(ref, "/"); ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		ref = rest
	}
	return strings.TrimPrefix(strings.ToLower(ref), "library/")
}
