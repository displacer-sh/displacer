package compose

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/moby/patternmatcher/ignorefile"
)

// DockerIgnore is what a build of dir with dockerfile leaves out of its
// context, as BuildKit reads it: the Dockerfile's own ignore file
// (<Dockerfile>.dockerignore beside it) if there is one, else
// dir/.dockerignore. dockerfile is relative to dir, or absolute; empty
// means Dockerfile. A missing file excludes nothing. The Dockerfile and the
// ignore file themselves always stay in, as docker build keeps them.
func DockerIgnore(dir, dockerfile string) ([]string, error) {
	if dockerfile == "" {
		dockerfile = "Dockerfile"
	}
	if !filepath.IsAbs(dockerfile) {
		dockerfile = filepath.Join(dir, dockerfile)
	}
	file := dockerfile + ".dockerignore"
	if _, err := os.Stat(file); err != nil {
		file = filepath.Join(dir, ".dockerignore")
	}
	pats, err := readIgnore(file)
	if err != nil || len(pats) == 0 {
		return pats, err
	}
	for _, keep := range []string{dockerfile, file} {
		if rel, err := filepath.Rel(dir, keep); err == nil && !strings.HasPrefix(rel, "..") {
			pats = append(pats, "!"+filepath.ToSlash(rel))
		}
	}
	return pats, nil
}

// readIgnore reads an ignore file's patterns; a missing file has none.
func readIgnore(name string) ([]string, error) {
	f, err := os.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	pats, err := ignorefile.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name(), err)
	}
	return pats, nil
}
