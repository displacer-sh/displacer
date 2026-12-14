// Package statefile is how displacer's own JSON state files carry a format
// version. A file with no version is version 1, the format every build wrote
// before versions existed. Reading runs the file through the migration steps
// up to the build's current version. Writing refuses to replace a file made
// by a newer build, so an old binary can't quietly destroy what a newer one
// stored. Writes are atomic.
//
// The version is a top-level key of the file's JSON object, "version" by
// default. A file that is a map of strings uses "$version" instead, written
// as a string, so an older build still reads the map and sees one more
// entry that nothing looks up.
package statefile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

// Step upgrades a file's JSON from version n+1 to n+2, where n is the step's
// index in Format.Steps. It sees and returns the file's bytes without the
// version key.
type Step func([]byte) ([]byte, error)

// Format says how one kind of file is versioned.
type Format struct {
	// Current is the version this build writes. A file with no version is
	// version 1.
	Current int
	// Steps[i] upgrades version i+1 to i+2. There are Current-1 of them.
	Steps []Step
	// StringMap is for a file that is a map of strings: its version is the
	// string value of the "$version" key.
	StringMap bool
}

// V1 is the format of a file that is a JSON object and has had no change
// since versions began.
var V1 = Format{Current: 1}

// StringMapV1 is V1 for a file that is a map of strings.
var StringMapV1 = Format{Current: 1, StringMap: true}

// TooNewError means a file was written by a newer build.
type TooNewError struct {
	// Path is the file.
	Path string
	// Found is the version the file carries, and Known the newest this
	// build understands.
	Found, Known int
}

// Error tells the person to upgrade, naming the file and both versions.
func (e *TooNewError) Error() string {
	return fmt.Sprintf("%s is format version %d, but this displacer only knows up to %d: upgrade displacer. It won't read or overwrite a file a newer version made",
		e.Path, e.Found, e.Known)
}

// key is the name of the top-level key that holds the version.
func (f Format) key() string {
	if f.StringMap {
		return "$version"
	}
	return "version"
}

// Version reports the version stamped in data: 1 when there is none.
func (f Format) Version(data []byte) (int, error) {
	m, ok, err := topLevel(data)
	if err != nil || !ok {
		return 1, err
	}
	raw, has := m[f.key()]
	if !has {
		return 1, nil
	}
	s := string(raw)
	if f.StringMap {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return 0, fmt.Errorf("bad %s: %w", f.key(), err)
		}
		s = str
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("bad %s %q", f.key(), s)
	}
	return n, nil
}

// topLevel parses data as a JSON object; ok is false for anything else
// (an array, or nothing).
func topLevel(data []byte) (m map[string]json.RawMessage, ok bool, err error) {
	d := bytes.TrimSpace(data)
	if len(d) == 0 || d[0] != '{' {
		return nil, false, nil
	}
	if err := json.Unmarshal(d, &m); err != nil {
		return nil, false, err
	}
	return m, true, nil
}

// Decode reads data into v, upgrading it from the version it carries. path
// only names the file in errors.
func (f Format) Decode(path string, data []byte, v any) error {
	have, err := f.Version(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if have > f.Current {
		return &TooNewError{Path: path, Found: have, Known: f.Current}
	}
	if m, ok, _ := topLevel(data); ok {
		delete(m, f.key())
		if data, err = json.Marshal(m); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	for n := have; n < f.Current; n++ {
		if data, err = f.Steps[n-1](data); err != nil {
			return fmt.Errorf("%s: upgrading from format %d: %w", path, n, err)
		}
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Encode is v as indented JSON with the current version stamped in as the
// first key. v must encode as a JSON object.
//
// The stamp is spliced into the indented text rather than added to a map
// and re-encoded, so v's own key order is kept.
func (f Format) Encode(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("statefile: encode: %w", err)
	}
	if len(b) < 2 || b[0] != '{' {
		return nil, errors.New("statefile: only a JSON object can carry a version")
	}
	stamp := fmt.Sprintf("%q: %d", f.key(), f.Current)
	if f.StringMap {
		stamp = fmt.Sprintf("%q: \"%d\"", f.key(), f.Current)
	}
	if string(b) == "{}" {
		return []byte("{\n  " + stamp + "\n}\n"), nil
	}
	out := append([]byte("{\n  "+stamp+","), b[1:]...)
	return append(out, '\n'), nil
}

// Load reads path into v. A missing file reports found false and leaves v
// alone.
func (f Format) Load(path string, v any) (found bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("statefile: %w", err)
	}
	return true, f.Decode(path, data, v)
}

// Check fails with a *TooNewError when the file at path is from a newer
// build. A missing or unreadable file passes: there's nothing to lose.
func (f Format) Check(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	have, err := f.Version(data)
	if err == nil && have > f.Current {
		return &TooNewError{Path: path, Found: have, Known: f.Current}
	}
	return nil
}

// Save writes v to path atomically with the given mode, unless the file
// there is from a newer build. The directory must exist.
func (f Format) Save(path string, v any, perm os.FileMode) error {
	b, err := f.Encode(v)
	if err != nil {
		return err
	}
	return f.SaveEncoded(path, b, perm)
}

// SaveEncoded is Save for bytes Encode made, for a caller that must encode
// while it holds a lock.
func (f Format) SaveEncoded(path string, b []byte, perm os.FileMode) error {
	if err := f.Check(path); err != nil {
		return err
	}
	return WriteAtomic(path, b, perm)
}

// WriteAtomic replaces path with data through a temporary file in the same
// directory, so a reader never sees half of it.
func WriteAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("statefile: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("statefile: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("statefile: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("statefile: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("statefile: %w", err)
	}
	return nil
}

// Wrap is a Step for a file whose top level was a bare list, or a map that
// can't take a version key: it becomes an object holding the old content
// under key.
func Wrap(key string) Step {
	return func(old []byte) ([]byte, error) {
		old = bytes.TrimSpace(old)
		if len(old) == 0 {
			return []byte("{}"), nil
		}
		return json.Marshal(map[string]json.RawMessage{key: old})
	}
}
