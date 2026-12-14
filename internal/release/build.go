package release

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"displacer.sh/displacer/internal/version"
)

// Build returns the manifest for a release's binaries. files maps a platform
// (linux-amd64) to its binary on disk. Each artifact's URL is its file name
// after baseURL, which is empty for a name relative to the manifest. The
// manifest is issued at now, to the second.
func Build(ver string, files map[string]string, baseURL string, now time.Time) (Manifest, error) {
	v, ok := version.Parse(ver)
	if !ok {
		return Manifest{}, fmt.Errorf("version %q isn't semver", ver)
	}
	if len(files) == 0 {
		return Manifest{}, errors.New("no binaries")
	}
	if baseURL != "" && !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}
	m := Manifest{Format: Format, Version: v, Proto: Proto, MinProto: MinProto, Issued: now.UTC().Truncate(time.Second),
		Artifacts: map[string]Artifact{}}
	for platform, path := range files {
		sum, size, err := hashFile(path)
		if err != nil {
			return Manifest{}, err
		}
		m.Artifacts[platform] = Artifact{URL: baseURL + filepath.Base(path), SHA256: sum, Size: size}
	}
	return m, nil
}

// CheckFiles checks each binary the manifest at manifestPath names by a
// relative URL against the file next to it: its size and sha256. Binaries
// at an absolute URL are published elsewhere and aren't checked.
func CheckFiles(m Manifest, manifestPath string) error {
	dir := filepath.Dir(manifestPath)
	for platform, a := range m.Artifacts {
		if strings.Contains(a.URL, "://") {
			continue
		}
		sum, size, err := hashFile(filepath.Join(dir, filepath.FromSlash(a.URL)))
		if err != nil {
			return fmt.Errorf("%s: %w", platform, err)
		}
		if sum != a.SHA256 || size != a.Size {
			return fmt.Errorf("%s: %s doesn't match the manifest", platform, a.URL)
		}
	}
	return nil
}

// hashFile returns a file's sha256 in hex and its size.
func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
