package agentsetup

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// object decodes a JSON object, or starts one for an empty file.
func object(b []byte) (map[string]any, error) {
	doc := map[string]any{}
	if len(bytes.TrimSpace(b)) == 0 {
		return doc, nil
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("not a JSON object: %w", err)
	}
	return doc, nil
}

// child is doc[key] as an object, made if missing.
func child(doc map[string]any, key string) (map[string]any, error) {
	v, ok := doc[key]
	if !ok || v == nil {
		m := map[string]any{}
		doc[key] = m
		return m, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s is not an object", key)
	}
	return m, nil
}

// list is doc[key] as a list, nil if missing.
func list(doc map[string]any, key string) ([]any, error) {
	v, ok := doc[key]
	if !ok || v == nil {
		return nil, nil
	}
	l, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%s is not a list", key)
	}
	return l, nil
}

// encode writes doc indented, and returns old unchanged when the content
// is the same, so formatting alone never counts as a change.
func encode(doc map[string]any, old []byte) ([]byte, error) {
	if len(bytes.TrimSpace(old)) > 0 {
		var prev any
		if json.Unmarshal(old, &prev) == nil {
			a, _ := json.Marshal(prev)
			b, _ := json.Marshal(doc)
			if bytes.Equal(a, b) {
				return old, nil
			}
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // the hook's shell command reads as written: >, &&
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
