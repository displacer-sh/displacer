package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"

	"displacer.sh/displacer/internal/redact"
	"displacer.sh/displacer/internal/version"
)

// Limits on what a channel may send. A manifest is a few hundred bytes and
// a signature at most a few KB (SLH-DSA's is about 8 KB).
const (
	maxManifest  = 1 << 20
	maxSignature = 64 << 10
	maxBinary    = 512 << 20
)

// CheckURL returns nil for a URL updates may come from: https, or http to a
// loopback address (a local test channel). Every byte is checked against a
// signature or a signed sha256 either way. TLS keeps a network attacker
// from holding an agent back on an old release by serving an old manifest.
func CheckURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	switch u.Scheme {
	case "https":
	case "http":
		if ip := net.ParseIP(u.Hostname()); u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return fmt.Errorf("%s: http is only for a loopback address; use https", redact.URL(raw))
		}
	default:
		return fmt.Errorf("%s: want an https URL", redact.URL(raw))
	}
	if u.Host == "" {
		return fmt.Errorf("%s: no host", redact.URL(raw))
	}
	return nil
}

// resolve returns ref (an artifact's URL) resolved against the manifest's
// URL, and refuses the result if [CheckURL] would.
func resolve(base, ref string) (string, error) {
	b, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	r, err := url.Parse(ref)
	if err != nil {
		return "", err
	}
	s := b.ResolveReference(r).String()
	return s, CheckURL(s)
}

// errTooBig is a response over its limit.
var errTooBig = errors.New("larger than allowed")

// get copies raw's body into w, at most limit bytes, with the Updater's
// client.
func (u *Updater) get(ctx context.Context, raw string, limit int64, w io.Writer) error {
	return get(ctx, u.client, raw, limit, w)
}

// get copies raw's body into w, at most limit bytes. A channel's URL may
// carry a token or a signature, so every URL in its errors is redacted.
func get(ctx context.Context, client *http.Client, raw string, limit int64, w io.Writer) error {
	if err := CheckURL(raw); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "displacer/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			ue.URL = redact.URL(ue.URL)
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", redact.URL(raw), resp.Status)
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("GET %s: %w", redact.URL(raw), err)
	}
	if n > limit {
		return fmt.Errorf("GET %s: %w (%d bytes)", redact.URL(raw), errTooBig, limit)
	}
	return nil
}
