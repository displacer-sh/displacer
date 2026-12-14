package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
)

// EnvFile is the env file to read: path if given (from --env-file), else
// DISPLACER_ENV_FILE, else .env in the config directory. explicit reports
// whether someone named it, in which case it must exist.
func EnvFile(path string, getenv func(string) string) (file string, explicit bool) {
	if path != "" {
		return path, true
	}
	if p := strings.TrimSpace(getenv("DISPLACER_ENV_FILE")); p != "" {
		return p, true
	}
	dir := strings.TrimSpace(getenv("DISPLACER_CONFIG_DIR"))
	if dir == "" {
		dir = DefaultDir()
	}
	return filepath.Join(dir, ".env"), false
}

// Environ is the variables Load reads: the env file chosen by EnvFile
// (parsed by godotenv), overlaid with the process environment, which wins. A
// missing default env file is normal; a missing file someone named is an
// error.
func Environ(envFile string) (map[string]string, error) {
	file, explicit := EnvFile(envFile, os.Getenv)
	vars, err := godotenv.Read(file)
	switch {
	case errors.Is(err, fs.ErrNotExist) && !explicit:
		vars = map[string]string{}
	case err != nil:
		return nil, fmt.Errorf("env file %s: %w", file, err)
	}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			vars[k] = v
		}
	}
	return vars, nil
}
