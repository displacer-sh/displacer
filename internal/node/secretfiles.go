package node

import (
	"fmt"
	"path"
	"strconv"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// secretMode is a file secret's mode when the compose file names none,
// as Docker Compose gives it.
const secretMode = 0o444

// secretFiles is a spec's file secrets as the engine puts them in the
// container (engine.Spec.Files). Their contents are never logged.
func secretFiles(secrets []wire.SecretFile) ([]engine.File, error) {
	if len(secrets) == 0 {
		return nil, nil
	}
	out := make([]engine.File, 0, len(secrets))
	for _, s := range secrets {
		if !path.IsAbs(s.Target) || path.Clean(s.Target) == "/" {
			return nil, fmt.Errorf("secret %s: target %q isn't an absolute file path", s.Name, s.Target)
		}
		if len(s.Data) > wire.MaxSecretSize {
			return nil, fmt.Errorf("secret %s is over the %d KiB a secret may hold", s.Name, wire.MaxSecretSize>>10)
		}
		f := engine.File{Path: path.Clean(s.Target), Data: s.Data, Mode: s.Mode}
		if f.Mode == 0 {
			f.Mode = secretMode
		}
		var err error
		if f.UID, err = ownerID(s.UID); err != nil {
			return nil, fmt.Errorf("secret %s: uid: %w", s.Name, err)
		}
		if f.GID, err = ownerID(s.GID); err != nil {
			return nil, fmt.Errorf("secret %s: gid: %w", s.Name, err)
		}
		out = append(out, f)
	}
	return out, nil
}

// ownerID is a numeric uid or gid; "" is root.
func ownerID(v string) (int, error) {
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(v, 10, 31)
	if err != nil {
		return 0, fmt.Errorf("%q isn't a number", v)
	}
	return int(n), nil
}
