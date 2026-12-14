package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/joho/godotenv"
)

// ReadEnvFile is the variables in the env file at path; a missing file has
// none.
func ReadEnvFile(path string) (map[string]string, error) {
	vars, err := godotenv.Read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("env file %s: %w", path, err)
	}
	return vars, nil
}

// LoadWith is the Config a daemon starting now would load if its env file
// held file: file overlaid with the process environment, which wins.
func LoadWith(file map[string]string) (Config, error) {
	vars := make(map[string]string, len(file))
	for k, v := range file {
		vars[k] = v
	}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			vars[k] = v
		}
	}
	return Load(vars)
}

// FromEnvironment reports whether the process environment sets key, which
// wins over the env file.
func FromEnvironment(key string) bool {
	_, ok := os.LookupEnv(key)
	return ok
}

// WriteEnvFile sets variables in the env file at path, creating it if need
// be: a variable given an empty value is removed. Other lines, comments
// included, are kept as they are; new variables go at the end.
func WriteEnvFile(path string, set map[string]string) error {
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read env file: %w", err)
	}
	done := map[string]bool{}
	var out []string
	text := strings.TrimRight(string(old), "\n")
	if text != "" {
		for _, line := range strings.Split(text, "\n") {
			key := lineKey(line)
			v, change := set[key]
			switch {
			case !change:
				out = append(out, line)
			case !done[key] && v != "":
				out = append(out, key+"="+quoteEnv(v))
			}
			if change {
				done[key] = true
			}
		}
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !done[k] && set[k] != "" {
			out = append(out, k+"="+quoteEnv(set[k]))
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("env file directory: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(out, "\n")+"\n"), 0o600); err != nil {
		return fmt.Errorf("write env file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace env file: %w", err)
	}
	return nil
}

// assignment matches a line that sets a variable, with or without export,
// and captures the variable's name.
var assignment = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=`)

// lineKey is the variable a line of an env file sets, or "".
func lineKey(line string) string {
	if m := assignment.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return ""
}

// quoteEnv writes v so godotenv reads it back as v.
func quoteEnv(v string) string {
	if !strings.ContainsAny(v, " \t#'\"\\$`=") {
		return v
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "\n", `\n`)
	return `"` + r.Replace(v) + `"`
}
