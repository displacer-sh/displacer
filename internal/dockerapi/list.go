package dockerapi

import (
	"context"

	"github.com/moby/moby/client"
)

// VolumeNames lists the names of every volume on the engine.
func (c *Client) VolumeNames(ctx context.Context) ([]string, error) {
	res, err := c.api.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return nil, wrap(err)
	}
	out := make([]string, 0, len(res.Items))
	for _, v := range res.Items {
		out = append(out, v.Name)
	}
	return out, nil
}

// NetworkList lists the networks that carry every label given as
// "key=value": name -> labels.
func (c *Client) NetworkList(ctx context.Context, labels ...string) (map[string]map[string]string, error) {
	res, err := c.api.NetworkList(ctx, client.NetworkListOptions{Filters: make(client.Filters).Add("label", labels...)})
	if err != nil {
		return nil, wrap(err)
	}
	out := make(map[string]map[string]string, len(res.Items))
	for _, n := range res.Items {
		out[n.Name] = n.Labels
	}
	return out, nil
}

// ImageTags lists the tags of every image on the engine.
func (c *Client) ImageTags(ctx context.Context) ([]string, error) {
	res, err := c.api.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, wrap(err)
	}
	var out []string
	for _, im := range res.Items {
		out = append(out, im.RepoTags...)
	}
	return out, nil
}
