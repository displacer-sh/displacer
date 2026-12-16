package rabbitmq

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// carried are the definitions a worktree's vhost gets from the base's:
// its layout and who may use it. Runtime parameters (shovels, federation
// upstreams) are left out, since they would consume the base's sources.
var carried = []string{"exchanges", "queues", "bindings", "policies", "permissions", "topic_permissions"}

// definitions are a node's, as export_definitions writes them: each kind
// a list of objects that name their vhost.
type definitions map[string]json.RawMessage

// forVhost is the definitions of vhost from among defs, moved to vhost
// to, and the users they give permissions to.
func forVhost(defs definitions, from, to string) (definitions, []string, error) {
	out := definitions{}
	var users []string
	for _, kind := range carried {
		raw, ok := defs[kind]
		if !ok {
			continue
		}
		var items []map[string]any
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, nil, fmt.Errorf("definitions' %s: %w", kind, err)
		}
		var kept []map[string]any
		for _, it := range items {
			if it["vhost"] != from {
				continue
			}
			it["vhost"] = to
			kept = append(kept, it)
			if u, ok := it["user"].(string); ok && kind == "permissions" {
				users = append(users, u)
			}
		}
		if len(kept) == 0 {
			continue
		}
		b, err := json.Marshal(kept)
		if err != nil {
			return nil, nil, err
		}
		out[kind] = b
	}
	return out, users, nil
}

// copyLayout makes from's exchanges, queues, bindings, policies and
// permissions again in to, and returns the users given permissions.
func (a admin) copyLayout(ctx context.Context, from, to string) ([]string, error) {
	defs, err := a.export(ctx)
	if err != nil {
		return nil, err
	}
	mine, users, err := forVhost(defs, from, to)
	if err != nil || len(mine) == 0 {
		return users, err
	}
	b, err := json.Marshal(mine)
	if err != nil {
		return nil, err
	}
	return users, a.importDefs(ctx, b)
}

// export is the node's definitions, read through Stream when there is
// one, since Exec's output is capped.
func (a admin) export(ctx context.Context) (definitions, error) {
	cmd := []string{"rabbitmqctl", "-q", "export_definitions", "-", "--format", "json"}
	var out []byte
	if a.s.Stream != nil {
		var buf bytes.Buffer
		if err := a.s.Stream(ctx, cmd, nil, nil, &buf); err != nil {
			return nil, err
		}
		out = buf.Bytes()
	} else {
		s, err := a.s.Exec(ctx, cmd)
		if err != nil {
			return nil, err
		}
		out = []byte(s)
	}
	var defs definitions
	if err := json.Unmarshal(out, &defs); err != nil {
		return nil, fmt.Errorf("reading the node's definitions (%d bytes): %w", len(out), err)
	}
	return defs, nil
}

// importScript writes the definitions, from $DX_DEFINITIONS or else
// stdin, to a temporary file and imports them: import_definitions reading
// stdin itself doesn't end.
const importScript = `f=$(mktemp) || exit 1
if [ -n "$DX_DEFINITIONS" ]; then printf '%s' "$DX_DEFINITIONS" > "$f"; else cat > "$f"; fi
rabbitmqctl -q import_definitions "$f"; rc=$?
rm -f "$f"
exit $rc`

// importDefs imports defs into the node, through stdin when Stream is
// set, else in the environment.
func (a admin) importDefs(ctx context.Context, defs []byte) error {
	cmd := []string{"sh", "-c", importScript}
	if a.s.Stream != nil {
		return a.s.Stream(ctx, cmd, nil, bytes.NewReader(defs), &bytes.Buffer{})
	}
	_, err := a.s.Exec(ctx, cmd, "DX_DEFINITIONS="+string(defs))
	return err
}
