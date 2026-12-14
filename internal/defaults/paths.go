package defaults

import "path/filepath"

// stateDirName is the project's per-user state directory.
const stateDirName = ".displacer"

// Path is the defaults file of the project in dir.
func Path(dir string) string { return filepath.Join(dir, FileName) }

// StateDir is the project's per-user state directory.
func StateDir(dir string) string { return filepath.Join(dir, stateDirName) }
