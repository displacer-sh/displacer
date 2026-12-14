package controller

import (
	"io"

	"github.com/moby/go-archive"

	"displacer.sh/displacer/internal/compose"
)

// TarContext is dir as a build-context tar stream for dockerfile, leaving
// out what its ignore file excludes (the Dockerfile's own, else
// .dockerignore; full syntax, negations included) and displacer's own state.
// The caller closes it.
func TarContext(dir, dockerfile string) (io.ReadCloser, error) {
	excludes, err := compose.DockerIgnore(dir, dockerfile)
	if err != nil {
		return nil, err
	}
	return archive.TarWithOptions(dir, &archive.TarOptions{
		ExcludePatterns: append([]string{".git", ".displacer"}, excludes...),
	})
}
