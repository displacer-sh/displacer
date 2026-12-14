package dockerapi

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/moby/moby/client"

	"displacer.sh/displacer/internal/engine"
)

// volumeRoot is where a helper container mounts the volume.
const volumeRoot = engine.VolumeRoot

// VolumeState is what a node knows about one named volume.
type VolumeState = engine.VolumeState

// EngineID identifies the Docker engine, so two nodes sharing one engine
// can tell.
func (c *Client) EngineID(ctx context.Context) (string, error) {
	res, err := c.api.Info(ctx, client.InfoOptions{})
	if err != nil {
		return "", err
	}
	return res.Info.ID, nil
}

// VolumeSizes is the engine's size for each volume it measured.
func (c *Client) VolumeSizes(ctx context.Context) (map[string]int64, error) {
	res, err := c.api.DiskUsage(ctx, client.DiskUsageOptions{Volumes: true})
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, v := range res.Volumes.Items {
		if v.UsageData != nil && v.UsageData.Size >= 0 {
			out[v.Name] = v.UsageData.Size
		}
	}
	return out, nil
}

// VolumeInspect reports whether a volume exists and whether it is empty,
// reading at most its first two archive entries through a helper
// container of image helper.
func (c *Client) VolumeInspect(ctx context.Context, name, helper string) (VolumeState, error) {
	st := VolumeState{Size: -1}
	if _, err := c.api.VolumeInspect(ctx, name, client.VolumeInspectOptions{}); err != nil {
		if err = wrap(err); errors.Is(err, ErrNotFound) {
			return st, nil
		}
		return st, err
	}
	st.Exists = true
	rc, err := c.VolumeExport(ctx, name, helper)
	if err != nil {
		return st, err
	}
	defer func() { _ = rc.Close() }()
	tr := tar.NewReader(rc)
	st.Empty = true
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return st, nil
		}
		if err != nil {
			return st, err
		}
		if strings.Trim(h.Name, "/") != volumeRoot {
			st.Empty = false
			return st, nil
		}
	}
}

// VolumeExport streams a volume as a tar archive whose entries are under
// "v/". Closing the reader removes the helper container.
func (c *Client) VolumeExport(ctx context.Context, name, helper string) (io.ReadCloser, error) {
	id, err := c.volumeHelper(ctx, name, helper)
	if err != nil {
		return nil, err
	}
	res, err := c.api.CopyFromContainer(ctx, id, client.CopyFromContainerOptions{SourcePath: "/" + volumeRoot})
	if err != nil {
		c.removeHelper(ctx, id)
		return nil, wrap(err)
	}
	return &helperReader{ReadCloser: res.Content, done: func() { c.removeHelper(ctx, id) }}, nil
}

// helperReader is a volume archive that removes its helper container when
// closed.
type helperReader struct {
	io.ReadCloser
	done func()
}

// Close closes the archive and removes the helper.
func (h *helperReader) Close() error {
	err := h.ReadCloser.Close()
	h.done()
	return err
}

// VolumeImport creates a volume (labels on creation) and fills it from a
// tar archive made by VolumeExport. It refuses a volume that already holds
// data. The archive is re-read entry by entry on its way to the engine, so
// a stream cut short, or an entry outside "v/", is an error. When both the
// archive and the engine fail, the archive's error wins, since it says
// more. It returns the archive's length in bytes.
func (c *Client) VolumeImport(ctx context.Context, name, helper string, labels map[string]string, r io.Reader) (int64, error) {
	st, err := c.VolumeInspect(ctx, name, helper)
	if err != nil {
		return 0, err
	}
	if st.Exists && !st.Empty {
		return 0, fmt.Errorf("volume %s already holds data", name)
	}
	if !st.Exists {
		if _, err := c.api.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Labels: engine.Stamp(labels)}); err != nil {
			return 0, wrap(err)
		}
	}
	id, err := c.volumeHelper(ctx, name, helper)
	if err != nil {
		return 0, err
	}
	defer c.removeHelper(ctx, id)
	cr := &engine.CountReader{R: r}
	pr, pw := io.Pipe()
	checked := make(chan error, 1)
	go func() {
		err := engine.CheckVolumeArchive(tar.NewReader(cr), tar.NewWriter(pw))
		_ = pw.CloseWithError(err)
		checked <- err
	}()
	_, err = c.api.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: "/", Content: pr})
	// Unblocks the checker if the engine stopped reading early.
	_ = pr.CloseWithError(engine.ErrArchiveStopped)
	if cerr := <-checked; cerr != nil && !errors.Is(cerr, engine.ErrArchiveStopped) {
		return cr.N, cerr
	}
	return cr.N, wrap(err)
}

// VolumeExists reports whether a volume exists, without reading it.
func (c *Client) VolumeExists(ctx context.Context, name string) (bool, error) {
	_, err := c.api.VolumeInspect(ctx, name, client.VolumeInspectOptions{})
	if err = wrap(err); errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// VolumeRemove removes a volume; a missing one is not an error.
func (c *Client) VolumeRemove(ctx context.Context, name string) error {
	_, err := c.api.VolumeRemove(ctx, name, client.VolumeRemoveOptions{})
	if err = wrap(err); errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// volumeHelper creates a container with the volume at /v. Unstarted,
// it's for the archive API; cmd is what it runs if it's started, once.
func (c *Client) volumeHelper(ctx context.Context, volume, image string, cmd ...string) (string, error) {
	if err := c.EnsureImage(ctx, image); err != nil {
		return "", fmt.Errorf("helper image: %w", err)
	}
	if len(cmd) == 0 {
		cmd = []string{"true"}
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return c.ContainerCreate(ctx, ContainerSpec{
		Name: "dx_volume_" + hex.EncodeToString(b), Image: image,
		Entrypoint: cmd, Job: true,
		Labels: map[string]string{"io.displacer.role": "volume-helper", "io.displacer.volume": volume},
		Binds:  []string{volume + ":/" + volumeRoot},
	})
}

// removeHelper removes a helper container, even after ctx is canceled.
func (c *Client) removeHelper(ctx context.Context, id string) {
	_ = c.ContainerRemove(context.WithoutCancel(ctx), id)
}
