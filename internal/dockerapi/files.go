package dockerapi

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"path"
	"time"

	"github.com/moby/moby/client"

	"displacer.sh/displacer/internal/engine"
)

// CopyFiles puts files in a created container, before it starts: each at
// its path, with its mode and owner. Missing parent directories are made
// by the engine; existing ones keep their own mode and owner.
func (c *Client) CopyFiles(ctx context.Context, id string, files []engine.File) error {
	b, err := filesTar(files)
	if err != nil {
		return err
	}
	_, err = c.api.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: "/", Content: bytes.NewReader(b)})
	if err != nil {
		return fmt.Errorf("putting files in the container: %w", wrap(err))
	}
	return nil
}

// filesTar is files as a tar archive rooted at /, without directory
// entries, so a directory already in the image is left as it is.
func filesTar(files []engine.File) ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range files {
		p := path.Clean(f.Path)
		if !path.IsAbs(p) || p == "/" {
			return nil, fmt.Errorf("file path %q isn't an absolute file path", f.Path)
		}
		hd := &tar.Header{
			Typeflag: tar.TypeReg, Name: p[1:], Size: int64(len(f.Data)),
			Mode: int64(f.Mode & 0o7777), Uid: f.UID, Gid: f.GID, ModTime: time.Unix(0, 0),
		}
		if err := tw.WriteHeader(hd); err != nil {
			return nil, err
		}
		if _, err := tw.Write(f.Data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
