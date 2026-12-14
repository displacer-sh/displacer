// Package redact keeps secrets out of log lines: attributes whose names
// say they hold one, credentials in URLs, and key=value secrets in free
// text such as error messages. It's the last line of defense. A log call
// that would print a secret is fixed where it's made.
package redact

import (
	"net/url"
	"regexp"
	"strings"
)

// Mask is what a redacted value reads as.
const Mask = "[redacted]"

// urlMask stands in for a URL's credentials and query values. It has no
// characters a URL would escape.
const urlMask = "REDACTED"

// secretWords are parts of attribute names that hold a secret.
var secretWords = []string{
	"token", "secret", "password", "passwd", "passphrase", "credential",
	"apikey", "api_key", "privatekey", "private_key", "authorization", "cookie", "proof",
}

// secretNames are whole attribute names that hold a secret: a join code
// and its words.
var secretNames = map[string]bool{"code": true, "join_code": true, "joincode": true, "words": true}

// Key reports whether an attribute named key holds a secret. A dotted key
// (a group's attribute) is judged by its last part.
func Key(key string) bool {
	if i := strings.LastIndexByte(key, '.'); i >= 0 {
		key = key[i+1:]
	}
	k := strings.ToLower(key)
	if secretNames[k] {
		return true
	}
	for _, w := range secretWords {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

var (
	// urlRE is anything that looks like a URL with a scheme, up to the
	// first space, quote or angle bracket.
	urlRE = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"'<>]+`)
	// kvRE is a secret's name, =, and its value in free text.
	kvRE = regexp.MustCompile(`(?i)\b([a-z_-]*(?:token|password|passwd|secret|api[_-]?key|signature|credential)|sig)=([^\s&"',;]+)`)
	// bearerRE is an HTTP authorization header's bearer token.
	bearerRE = regexp.MustCompile(`(?i)\b(bearer) [a-z0-9._~+/=-]{8,}`)
)

// String is s with any credentials in URLs, key=value secrets and
// authorization headers masked. Text with none comes back unchanged.
func String(s string) string {
	if strings.Contains(s, "://") {
		s = urlRE.ReplaceAllStringFunc(s, URL)
	}
	if strings.ContainsRune(s, '=') {
		s = kvRE.ReplaceAllString(s, "${1}="+Mask)
	}
	if strings.ContainsRune(s, ' ') {
		s = bearerRE.ReplaceAllString(s, "${1} "+Mask)
	}
	return s
}

// URL is raw with its credentials masked and its query's values masked,
// since a signed download URL carries its signature there. Something that
// doesn't parse as a URL comes back unchanged.
func URL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	if u.User != nil {
		u.User = url.User(urlMask)
	}
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			q[k] = []string{urlMask}
		}
		u.RawQuery = q.Encode()
	}
	u.Fragment, u.RawFragment = "", ""
	return u.String()
}
