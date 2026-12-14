package kube

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// GHCR doesn't delete through the registry API. Its images are GitHub
// packages, each digest a package version, and a version is deleted
// through GitHub's REST API with a token that has admin on the package
// (a classic PAT with delete:packages, which a push login for GHCR
// usually is). The package belongs to an organization or a user: the
// first path part of the image name.

// githubAPI is GitHub's REST API, where GHCR's deletes go.
const githubAPI = "https://api.github.com"

// ghcrVersion is a package version as GitHub lists it: its name is the
// digest.
type ghcrVersion struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ghcrDelete deletes repo@digest from GHCR. It tries the package as an
// organization's and then as a user's. A digest no version has is gone
// already, which counts as deleted.
func (e *Engine) ghcrDelete(ctx context.Context, t target, repo, digest string) error {
	_, token, err := userPass(t.auth)
	if err != nil {
		return err
	}
	bases, err := e.ghcrPackage(repo)
	if err != nil {
		return err
	}
	for _, pkgURL := range bases {
		base := pkgURL + "/versions"
		id, found, err := ghcrFind(ctx, token, base, digest)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		status, err := ghcrDo(ctx, token, http.MethodDelete, fmt.Sprintf("%s/%d", base, id), nil)
		switch {
		case err != nil:
			return err
		case status == http.StatusNoContent || status == http.StatusNotFound:
			return nil
		default:
			return fmt.Errorf("GitHub refused deleting %s@%s: %d (the login needs delete:packages)", repo, digest, status)
		}
	}
	return nil
}

// ghcrPackage returns the API URLs repo's package may have: an
// organization's or a user's.
func (e *Engine) ghcrPackage(repo string) ([]string, error) {
	owner, pkg, ok := strings.Cut(strings.TrimPrefix(repo, "ghcr.io/"), "/")
	if !ok {
		return nil, fmt.Errorf("%s: not a GHCR package", repo)
	}
	var out []string
	for _, kind := range []string{"orgs", "users"} {
		out = append(out, fmt.Sprintf("%s/%s/%s/packages/container/%s", e.githubAPI, kind, url.PathEscape(owner), url.PathEscape(pkg)))
	}
	return out, nil
}

// ghcrDeletePackage deletes repo's whole package, since GitHub won't
// delete a package's last version on its own. A package that's neither an
// organization's nor a user's is gone already.
func (e *Engine) ghcrDeletePackage(ctx context.Context, t target, repo string) error {
	_, token, err := userPass(t.auth)
	if err != nil {
		return err
	}
	bases, err := e.ghcrPackage(repo)
	if err != nil {
		return err
	}
	for _, u := range bases {
		status, err := ghcrDo(ctx, token, http.MethodDelete, u, nil)
		switch {
		case err != nil:
			return err
		case status == http.StatusNoContent:
			return nil
		case status != http.StatusNotFound:
			return fmt.Errorf("GitHub refused deleting %s: %d (the login needs delete:packages)", repo, status)
		}
	}
	return nil
}

// ghcrFind looks through a package's versions for digest's ID, up to 50
// pages of 100.
func ghcrFind(ctx context.Context, token, base, digest string) (int64, bool, error) {
	for page := 1; page <= 50; page++ {
		var vs []ghcrVersion
		status, err := ghcrDo(ctx, token, http.MethodGet, fmt.Sprintf("%s?per_page=100&page=%d", base, page), &vs)
		switch {
		case err != nil:
			return 0, false, err
		case status == http.StatusNotFound:
			return 0, false, nil
		case status != http.StatusOK:
			return 0, false, fmt.Errorf("listing GHCR package versions: %d (the login needs read:packages)", status)
		}
		for _, v := range vs {
			if v.Name == digest {
				return v.ID, true, nil
			}
		}
		if len(vs) < 100 {
			return 0, false, nil
		}
	}
	return 0, false, nil
}

// ghcrDo makes one GitHub API call, decoding a 200's body into out.
func ghcrDo(ctx context.Context, token, method, u string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusOK && out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return 0, err
		}
	}
	return resp.StatusCode, nil
}
