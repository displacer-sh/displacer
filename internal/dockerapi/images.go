package dockerapi

import (
	"context"
	"errors"
	"io"

	"github.com/distribution/reference"
	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/jsonmessage"

	"displacer.sh/displacer/internal/engine"
)

// EnsureImage pulls ref if it isn't present. A ref without a tag or digest
// gets :latest.
func (c *Client) EnsureImage(ctx context.Context, ref string) error {
	_, err := c.EnsureImagePulled(ctx, ref)
	return err
}

// EnsureImagePulled is EnsureImage that says whether it had to pull.
func (c *Client) EnsureImagePulled(ctx context.Context, ref string) (pulled bool, err error) {
	if _, err := c.Image(ctx, ref); err == nil {
		return false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return false, err
	}
	return true, c.PullImage(ctx, ref, "")
}

// PullImage pulls ref, present or not. auth is Docker's X-Registry-Auth
// (registry.Login.Header); "" pulls anonymously.
func (c *Client) PullImage(ctx context.Context, ref, auth string) error {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return err
	}
	resp, err := c.api.ImagePull(ctx, reference.TagNameOnly(named).String(), client.ImagePullOptions{RegistryAuth: auth})
	if err != nil {
		return err
	}
	return resp.Wait(ctx)
}

// ImageInfo is what displacer needs to know about a local image.
type ImageInfo = engine.ImageInfo

// Image inspects a local image; ErrNotFound if it isn't here.
func (c *Client) Image(ctx context.Context, ref string) (ImageInfo, error) {
	res, err := c.api.ImageInspect(ctx, ref)
	if err != nil {
		return ImageInfo{}, wrap(err)
	}
	return ImageInfo{ID: res.ID, Size: res.Size}, nil
}

// ImagesInUse is the IDs of the images every container on the engine was
// created from, running or not, whoever made it.
func (c *Client) ImagesInUse(ctx context.Context) (map[string]bool, error) {
	res, err := c.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, wrap(err)
	}
	ids := make(map[string]bool, len(res.Items))
	for _, ct := range res.Items {
		ids[ct.ImageID] = true
	}
	return ids, nil
}

// ImageRemove untags ref, and deletes the image if that was its last tag.
// It never forces: an image a container uses stays.
func (c *Client) ImageRemove(ctx context.Context, ref string) error {
	_, err := c.api.ImageRemove(ctx, ref, client.ImageRemoveOptions{PruneChildren: true})
	return wrap(err)
}

// ImageBuild builds tag from a tar context stream, returning the first build
// error.
func (c *Client) ImageBuild(ctx context.Context, tarCtx io.Reader, tag, dockerfile string) error {
	res, err := c.api.ImageBuild(ctx, tarCtx, client.ImageBuildOptions{
		Tags:       []string{tag},
		Dockerfile: dockerfile,
		Remove:     true,
	})
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	return jsonmessage.DisplayJSONMessagesStream(res.Body, io.Discard, 0, false, nil)
}
