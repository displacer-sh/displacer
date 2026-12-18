package controller

import (
	"fmt"
	"io"
	"os"
	"slices"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

// A service's secrets and configs go with it, as files the node puts in
// its container (wire.SecretFile serves both: they differ only in their
// default target, which compose has already applied). SpecFor names each
// one in the spec, without its contents, so a placement can be checked
// against what a node can run, and ReadSecrets reads the files on this
// machine just before the service starts, so an edit reaches the next up
// or move. Inline and environment sources were read with the compose
// file. The contents are in the spec only on its way to the node. They
// are hashed into the fingerprint label like everything else in the spec,
// never written out themselves: a config may hold a credential too.

// secretFiles is s's secrets and configs as a spec names them, without
// their contents.
func secretFiles(s *compose.Service) []wire.SecretFile {
	if len(s.Secrets) == 0 {
		return nil
	}
	out := make([]wire.SecretFile, 0, len(s.Secrets))
	for _, sec := range s.Secrets {
		out = append(out, wire.SecretFile{Name: sec.Name, Target: sec.Target, Mode: sec.Mode, UID: sec.UID, GID: sec.GID})
	}
	return out
}

// ReadSecrets fills in the contents of spec's secrets and configs from
// the files s names, or from their inline contents. One over
// wire.MaxSecretSize is refused. spec's Secrets are replaced, not changed
// in place, so a copy of spec made earlier keeps what it had.
func ReadSecrets(s *compose.Service, spec *wire.ServiceSpec) error {
	if len(spec.Secrets) == 0 {
		return nil
	}
	out := slices.Clone(spec.Secrets)
	for i := range out {
		// A target holds one file, so it names the secret or config.
		j := slices.IndexFunc(s.Secrets, func(sec compose.Secret) bool { return sec.Name == out[i].Name && sec.Target == out[i].Target })
		if j < 0 {
			return fmt.Errorf("%s: %s isn't in the compose file", s.Name, out[i].Name)
		}
		sec := s.Secrets[j]
		b, err := secretData(sec)
		if err != nil {
			return fmt.Errorf("%s: %s %s: %w", s.Name, sec.Kind, sec.Name, err)
		}
		out[i].Data = b
	}
	spec.Secrets = out
	return nil
}

// secretData is sec's contents: its file's, or its inline ones.
func secretData(sec compose.Secret) ([]byte, error) {
	if sec.File != "" {
		return readSecret(sec.File)
	}
	if len(sec.Content) > wire.MaxSecretSize {
		return nil, fmt.Errorf("its contents are over the %d KiB it may hold", wire.MaxSecretSize>>10)
	}
	return slices.Clone(sec.Content), nil
}

// readSecret reads a secret file of at most wire.MaxSecretSize bytes.
func readSecret(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if fi, err := f.Stat(); err != nil {
		return nil, err
	} else if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s isn't a regular file", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, wire.MaxSecretSize+1))
	if err != nil {
		return nil, err
	}
	if len(b) > wire.MaxSecretSize {
		return nil, fmt.Errorf("%s is over the %d KiB it may hold", path, wire.MaxSecretSize>>10)
	}
	return b, nil
}
