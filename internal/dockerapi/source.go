package dockerapi

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"displacer.sh/displacer/internal/engine"
)

// A synced source's copy is a volume that a helper container keeps: it
// mounts the volume at /v and runs displacer-source's idle, and the node
// runs displacer-source's actions in it with exec. Docker's own root
// writes the volume, so the agent needs no access to Docker's directories
// and runs as an ordinary user, against rootless Docker too.

// maxReadFile is the most ReadFile reads: it's for /etc/passwd and the
// like.
const maxReadFile = 4 << 20

// SourceHelper is the ID of volume's running source helper, started from
// image with cmd if none runs. It makes the volume, with labels, if it
// isn't there. A helper that ended stays until the next call or the
// volume's removal takes it away.
func (c *Client) SourceHelper(ctx context.Context, volume, image string, labels map[string]string, cmd []string) (string, error) {
	name := "dx_source_" + volume
	if ci, err := c.ContainerInspect(ctx, name); err == nil {
		if ci.State != nil && ci.State.Running {
			return ci.ID, nil
		}
		if err := c.ContainerRemove(ctx, ci.ID); err != nil {
			return "", err
		}
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	if err := c.EnsureImage(ctx, image); err != nil {
		return "", fmt.Errorf("helper image: %w", err)
	}
	if err := c.ensureVolume(ctx, volume, labels); err != nil {
		return "", err
	}
	// No project label: the helper isn't one of the project's workloads.
	l := map[string]string{"io.displacer.role": "source-helper", "io.displacer.volume": volume}
	id, err := c.ContainerCreate(ctx, ContainerSpec{
		Name: name, Image: image, Entrypoint: cmd, Job: true, Labels: l,
		Binds: []string{volume + ":/" + volumeRoot}, NetworkMode: "none",
	})
	if cerrdefs.IsConflict(err) { // another call made it first
		ci, ierr := c.ContainerInspect(ctx, name)
		if ierr != nil {
			return "", ierr
		}
		return ci.ID, nil
	}
	if err != nil {
		return "", err
	}
	if err := c.ContainerStart(ctx, id); err != nil {
		c.removeHelper(ctx, id)
		return "", err
	}
	return id, nil
}

// RemoveSourceHelper removes volume's source helper, if it has one, so the
// volume can be removed.
func (c *Client) RemoveSourceHelper(ctx context.Context, volume string) error {
	err := c.ContainerRemove(ctx, "dx_source_"+volume)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// ensureVolume makes volume with labels if it isn't there.
func (c *Client) ensureVolume(ctx context.Context, volume string, labels map[string]string) error {
	_, err := c.api.VolumeInspect(ctx, volume, client.VolumeInspectOptions{})
	if err = wrap(err); errors.Is(err, ErrNotFound) {
		_, err = c.api.VolumeCreate(ctx, client.VolumeCreateOptions{Name: volume, Labels: engine.Stamp(labels)})
		return wrap(err)
	}
	return err
}

// ImageFiles reads files from image, by creating a container from it that
// never starts. A file the image doesn't have reads as empty.
func (c *Client) ImageFiles(ctx context.Context, image string, paths ...string) ([][]byte, error) {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	id, err := c.ContainerCreate(ctx, ContainerSpec{Name: "dx_files_" + hex.EncodeToString(b), Image: image,
		Entrypoint: []string{"true"}, Job: true, NetworkMode: "none"})
	if err != nil {
		return nil, err
	}
	defer c.removeHelper(ctx, id)
	out := make([][]byte, len(paths))
	for i, p := range paths {
		b, err := c.readFile(ctx, id, p)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		out[i] = b
	}
	return out, nil
}

// readFile reads one regular file from a created container.
func (c *Client) readFile(ctx context.Context, id, p string) ([]byte, error) {
	res, err := c.api.CopyFromContainer(ctx, id, client.CopyFromContainerOptions{SourcePath: p})
	if err != nil {
		return nil, wrap(err)
	}
	defer func() { _ = res.Content.Close() }()
	tr := tar.NewReader(res.Content)
	h, err := tr.Next()
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", p, err)
	}
	if h.Typeflag != tar.TypeReg || path.Base(h.Name) != path.Base(p) {
		return nil, fmt.Errorf("%s isn't a regular file", p)
	}
	b, err := io.ReadAll(io.LimitReader(tr, maxReadFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxReadFile {
		return nil, fmt.Errorf("%s is over %d MiB", p, maxReadFile>>20)
	}
	return b, nil
}
