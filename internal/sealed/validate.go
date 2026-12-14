package sealed

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"filippo.io/age"
)

// checkEnv refuses an empty environment name.
func checkEnv(env string) error {
	if env == "" {
		return errors.New("sealed: environment name is empty")
	}
	return nil
}

// checkValues refuses names that aren't environment variable names and
// values a process environment can't carry. It refuses invalid UTF-8
// because encoding/json would silently replace it. Errors name the key,
// never the value.
func checkValues(values map[string]string) error {
	for _, k := range Names(values) {
		if !isEnvName(k) {
			return fmt.Errorf("sealed: %q is not an environment variable name", k)
		}
		v := values[k]
		if strings.IndexByte(v, 0) >= 0 {
			return fmt.Errorf("sealed: value of %s contains a NUL byte", k)
		}
		if !utf8.ValidString(v) {
			return fmt.Errorf("sealed: value of %s is not valid UTF-8", k)
		}
	}
	return nil
}

// isEnvName reports whether s matches [A-Za-z_][A-Za-z0-9_]*.
func isEnvName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		letter := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_'
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// recipients checks the list and returns the sorted IDs and age recipients.
func recipients(to []Recipient) ([]string, []age.Recipient, error) {
	if len(to) == 0 {
		return nil, nil, errors.New("sealed: no recipients")
	}
	ids := make([]string, 0, len(to))
	recips := make([]age.Recipient, 0, len(to))
	seen := make(map[string]bool, len(to))
	for _, r := range to {
		if r.ID == "" {
			return nil, nil, errors.New("sealed: a recipient has an empty ID")
		}
		if seen[r.ID] {
			return nil, nil, fmt.Errorf("sealed: recipient %q is listed twice", r.ID)
		}
		seen[r.ID] = true
		ar, err := newRecipient(r.Box)
		if err != nil {
			return nil, nil, fmt.Errorf("sealed: recipient %q: %w", r.ID, err)
		}
		ids = append(ids, r.ID)
		recips = append(recips, ar)
	}
	slices.Sort(ids)
	return ids, recips, nil
}

// marshalPayload encodes p as JSON. Its error says nothing of the content.
func marshalPayload(p payload) ([]byte, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return nil, errors.New("sealed: encoding values failed")
	}
	return b, nil
}

// unmarshalPayload decodes in place (a json.Decoder would keep its own
// copy of the plaintext). Its error says nothing of the content.
func unmarshalPayload(b []byte, p *payload) error {
	if err := json.Unmarshal(b, p); err != nil {
		return errors.New("sealed: sealed contents are malformed")
	}
	return nil
}
