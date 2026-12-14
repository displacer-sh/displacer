package kube

import (
	"context"
	"strings"

	"github.com/docker/cli/cli/config/types"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/moby/buildkit/session"
	"github.com/moby/buildkit/session/auth/authprovider"
)

// A build's login reaches BuildKit through the build's session, asked
// for host by host, and the agent's own registry calls (the digest a
// workload pins, pruning) through go-containerregistry. Neither writes it
// to disk.

// pushSession returns what a Solve needs to push to t: its login, offered for
// t's host only.
func pushSession(t target) ([]session.Attachable, error) {
	if t.auth == "" {
		return nil, nil
	}
	user, pass, err := userPass(t.auth)
	if err != nil {
		return nil, err
	}
	reg, err := name.NewRegistry(t.registryHost())
	if err != nil {
		return nil, err
	}
	host := reg.RegistryStr()
	ours := func(h string) bool { // BuildKit asks for Docker Hub by its API host
		return h == host || host == name.DefaultRegistry && h == "registry-1.docker.io"
	}
	provide := func(_ context.Context, h string, _ []string, _ authprovider.ExpireCachedAuthCheck) (types.AuthConfig, error) {
		if !ours(h) {
			return types.AuthConfig{}, nil
		}
		return types.AuthConfig{Username: user, Password: pass, ServerAddress: h}, nil
	}
	return []session.Attachable{authprovider.NewDockerAuthProvider(authprovider.DockerAuthProviderConfig{
		AuthConfigProvider: provide,
	})}, nil
}

// registryHost returns the host part of t's push prefix ("ghcr.io/acme").
func (t target) registryHost() string {
	host, _, _ := strings.Cut(t.push, "/")
	return host
}

// parse parses ref, to be reached over plain HTTP when t is.
func (t target) parse(ref string) (name.Reference, error) {
	var opts []name.Option
	if t.insecure {
		opts = append(opts, name.Insecure)
	}
	return name.ParseReference(ref, opts...)
}

// remote returns the go-containerregistry options to reach t with its login.
func (t target) remote(ctx context.Context) ([]remote.Option, error) {
	opts := []remote.Option{remote.WithContext(ctx)}
	if t.auth == "" {
		return opts, nil
	}
	user, pass, err := userPass(t.auth)
	if err != nil {
		return nil, err
	}
	return append(opts, remote.WithAuth(&authn.Basic{Username: user, Password: pass})), nil
}
