package dockerapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/distribution/reference"
	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/jsonmessage"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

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
	return true, c.PullImage(ctx, ref, "", "")
}

// PullImage pulls ref, present or not. auth is Docker's X-Registry-Auth
// (registry.Login.Header); "" pulls anonymously. platform is
// "os/arch[/variant]"; "" is the engine's own.
func (c *Client) PullImage(ctx context.Context, ref, auth, platform string) error {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return err
	}
	opts := client.ImagePullOptions{RegistryAuth: auth}
	if p, err := platformOf(platform); err != nil {
		return err
	} else if p != nil {
		opts.Platforms = []ocispec.Platform{*p}
	}
	resp, err := c.api.ImagePull(ctx, reference.TagNameOnly(named).String(), opts)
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
	info := ImageInfo{ID: res.ID, Size: res.Size}
	if res.Config != nil {
		info.Ports = exposedTCP(res.Config.ExposedPorts)
		info.User = res.Config.User
	}
	return info, nil
}

// exposedTCP is the single TCP ports of an image's ExposedPorts ("5432/tcp",
// or "5432" for TCP), sorted. UDP ports and ranges are left out: a stand-in
// forwards single TCP ports.
func exposedTCP(exposed map[string]struct{}) []int {
	var out []int
	for k := range exposed {
		num, proto, _ := strings.Cut(k, "/")
		if proto != "" && !strings.EqualFold(proto, "tcp") {
			continue
		}
		p, err := strconv.Atoi(num)
		if err != nil || p < 1 || p > 65535 {
			continue
		}
		out = append(out, p)
	}
	slices.Sort(out)
	return slices.Compact(out)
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

// buildOptions is a build as Docker takes it: b.Push is ignored, since a
// Docker build stays on its engine.
func buildOptions(b engine.Build) client.ImageBuildOptions {
	o := client.ImageBuildOptions{Tags: []string{b.Tag}, Dockerfile: b.Dockerfile, Remove: true, Target: b.Target}
	if len(b.Args) > 0 {
		o.BuildArgs = map[string]*string{}
		for k, v := range b.Args {
			o.BuildArgs[k] = &v
		}
	}
	return o
}

// ImageBuild builds tag from a tar context stream, returning the first build
// error. It builds with BuildKit when the engine's default builder is
// BuildKit, as docker compose does: Dockerfiles count on it for # syntax
// lines, RUN --mount, heredocs and the predefined $BUILDPLATFORM and
// $TARGETARCH. The engine takes the tar as BuildKit's context, and a
// session (startBuildSession) answers BuildKit's requests for registry
// credentials with b.Login's, anonymous where it has none.
func (c *Client) ImageBuild(ctx context.Context, tarCtx io.Reader, b engine.Build) (err error) {
	opts := buildOptions(b)
	if ping, err := c.api.Ping(ctx, client.PingOptions{}); err == nil && ping.BuilderVersion == build.BuilderBuildKit {
		opts.Version = build.BuilderBuildKit
		s, err := c.startBuildSession(ctx, b.Login)
		if err != nil {
			return fmt.Errorf("build session: %w", err)
		}
		opts.SessionID = s.ID()
		defer func() {
			if serr := s.Stop(); err != nil && serr != nil {
				err = fmt.Errorf("%w (build session: %w)", err, serr)
			}
		}()
	}
	res, err := c.api.ImageBuild(ctx, tarCtx, opts)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	return jsonmessage.DisplayJSONMessagesStream(res.Body, io.Discard, 0, false, nil)
}
