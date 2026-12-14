package registry

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/distribution/reference"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// Login is the credentials one pull uses, and where they came from.
type Login struct {
	// Source says where the credentials came from, for logs and errors:
	// "docker config", "environment registry.acme". "" is anonymous.
	Source string
	// Scope is who else may share a check made with this login: the same
	// for everyone who resolves the same source ("config", "env:<name>").
	Scope string
	// Auth is the credentials themselves. It's empty for an anonymous
	// pull.
	Auth authn.AuthConfig
}

// Anonymous reports whether l carries no credentials.
func (l Login) Anonymous() bool {
	a := l.Auth
	return a.Username == "" && a.Password == "" && a.Auth == "" && a.IdentityToken == "" && a.RegistryToken == ""
}

// dockerAuth is Docker's AuthConfig, as the engine reads X-Registry-Auth.
type dockerAuth struct {
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	Auth          string `json:"auth,omitempty"`
	ServerAddress string `json:"serveraddress,omitempty"`
	IdentityToken string `json:"identitytoken,omitempty"`
	RegistryToken string `json:"registrytoken,omitempty"`
}

// Header is l as Docker's X-Registry-Auth header: base64url JSON. It is
// "" for an anonymous login.
func (l Login) Header() string {
	if l.Anonymous() {
		return ""
	}
	a := l.Auth
	b, _ := json.Marshal(dockerAuth{Username: a.Username, Password: a.Password, Auth: a.Auth,
		IdentityToken: a.IdentityToken, RegistryToken: a.RegistryToken})
	return base64.URLEncoding.EncodeToString(b)
}

// Check asks ref's registry for its manifest (a HEAD request) with l's
// credentials, so a shared engine can tell whether someone may use an
// image it already has. A HEAD doesn't count as a pull on Docker Hub.
// Errors carry no credentials.
func (l Login) Check(ctx context.Context, ref string) error {
	r, err := name.ParseReference(ref)
	if err != nil {
		return err
	}
	auth := authn.Anonymous
	if !l.Anonymous() {
		auth = authn.FromConfig(l.Auth)
	}
	if _, err := remote.Head(r, remote.WithAuth(auth), remote.WithContext(ctx)); err != nil {
		return fmt.Errorf("%s isn't reachable with %s: %w", ref, l.describe(), err)
	}
	return nil
}

// describe names l's source in an error.
func (l Login) describe() string {
	if l.Anonymous() {
		return "no registry login"
	}
	return "the login from " + l.Source
}

// Repo is ref's registry host and repository path ("ghcr.io/acme/api"),
// with Docker Hub's defaults filled in ("docker.io/library/postgres").
func Repo(ref string) (string, error) {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return "", err
	}
	return reference.Domain(named) + "/" + reference.Path(named), nil
}

// Host is ref's registry host ("docker.io" for Docker Hub).
func Host(ref string) (string, error) {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return "", err
	}
	return reference.Domain(named), nil
}

// Covers reports whether prefix covers ref's repository. A prefix is a
// host, or a host and the start of a path such as "ghcr.io/acme". It
// matches whole path parts, so "ghcr.io/acme" covers "ghcr.io/acme/api"
// but not "ghcr.io/acmeco/x". A bare name with no dot, colon or slash,
// other than "localhost", is a Docker Hub namespace, as docker reads it.
func Covers(prefix, ref string) bool {
	repo, err := Repo(ref)
	if err != nil {
		return false
	}
	prefix = strings.TrimSuffix(strings.TrimSpace(prefix), "/")
	if prefix == "" {
		return false
	}
	if !strings.Contains(prefix, "/") && !strings.Contains(prefix, ".") && !strings.Contains(prefix, ":") && prefix != "localhost" {
		prefix = "docker.io/" + prefix
	}
	return repo == prefix || strings.HasPrefix(repo, prefix+"/")
}

// ErrDenied is a refusal to use an image the caller can't reach.
var ErrDenied = errors.New("pull access denied")
