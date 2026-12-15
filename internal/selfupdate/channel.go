package selfupdate

import (
	"bytes"
	"context"
	"fmt"
	"net/http"

	"aead.dev/minisign"

	"displacer.sh/displacer/internal/release"
)

// Fetch returns a channel's manifest once its signature checks out against
// keys. It installs nothing: the laptop's daemon reads the channel this
// way to tell the app what's new.
func Fetch(ctx context.Context, client *http.Client, url string, keys []minisign.PublicKey) (release.Manifest, error) {
	var body, sig bytes.Buffer
	if err := get(ctx, client, url, maxManifest, &body); err != nil {
		return release.Manifest{}, fmt.Errorf("fetch the manifest: %w", err)
	}
	if err := get(ctx, client, url+".minisig", maxSignature, &sig); err != nil {
		return release.Manifest{}, fmt.Errorf("fetch the manifest's signature: %w", err)
	}
	return release.Verify(body.Bytes(), sig.Bytes(), keys)
}

// Resolve is ref, a URL a manifest names, made absolute against the
// channel's URL.
func Resolve(channel, ref string) (string, error) { return resolve(channel, ref) }
