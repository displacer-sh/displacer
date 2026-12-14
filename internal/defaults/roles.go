package defaults

import (
	"fmt"
	"os"
	"path/filepath"

	"displacer.sh/displacer/internal/statefile"
)

// Roles maps a role (remote included) to one of this user's agents, by
// name or address. It is per-user state, kept in the project's .displacer
// directory, which is never committed.
type Roles map[string]string

// rolesPath is the role mapping's file in the project in dir.
func rolesPath(dir string) string { return filepath.Join(StateDir(dir), "roles.json") }

// LoadRoles reads the role mapping of the project in dir; none is empty.
func LoadRoles(dir string) (Roles, error) {
	r := Roles{}
	if _, err := statefile.StringMapV1.Load(rolesPath(dir), &r); err != nil {
		return nil, err
	}
	return r, nil
}

// SaveRoles writes the role mapping of the project in dir. The first save
// also writes a .gitignore that keeps git out of the whole state
// directory, since everything in it is per-user.
func SaveRoles(dir string, r Roles) error {
	state := StateDir(dir)
	if err := os.MkdirAll(state, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", state, err)
	}
	if gi := filepath.Join(state, ".gitignore"); !exists(gi) {
		_ = os.WriteFile(gi, []byte("*\n"), 0o644)
	}
	return statefile.StringMapV1.Save(rolesPath(dir), r, 0o644)
}

// HasState reports whether the project in dir has saved placements, i.e.
// has been up before.
func HasState(dir string) bool { return exists(filepath.Join(StateDir(dir), "state.json")) }

// exists reports whether p exists.
func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
