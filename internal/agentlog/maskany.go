package agentlog

import (
	"bytes"
	"encoding/json"
	"fmt"

	"displacer.sh/displacer/internal/redact"
)

// maskAny is v, a value logged with slog.Any, with its secrets masked. A
// map, struct or slice is read as its JSON: the value under a key that
// names a secret is masked, and credentials in every string. What comes
// back is that JSON's shape (maps, slices, strings, numbers), which a
// handler prints as it would have printed v. A value with no JSON is its
// printed text, masked.
func maskAny(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return redact.String(fmt.Sprint(v))
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var g any
	if err := dec.Decode(&g); err != nil {
		return redact.String(fmt.Sprint(v))
	}
	return maskJSON(g)
}

// maskJSON masks a decoded JSON value in place and returns it.
func maskJSON(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			if redact.Key(k) {
				t[k] = redact.Mask
			} else {
				t[k] = maskJSON(e)
			}
		}
	case []any:
		for i, e := range t {
			t[i] = maskJSON(e)
		}
	case string:
		return redact.String(t)
	}
	return v
}
