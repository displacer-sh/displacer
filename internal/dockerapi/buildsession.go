package dockerapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"strings"

	"github.com/docker/cli/cli/config/types"
	"github.com/moby/buildkit/session"
	"github.com/moby/buildkit/session/auth/authprovider"
)

// A BuildKit build asks its client for registry credentials through a
// session, as `docker build` does: the engine calls back over a gRPC
// connection the client opens on /session. Without one, BuildKit can't
// even pull anonymously from a registry that answers with a token
// challenge (ghcr.io, docker.elastic.co), and fails with "no active
// sessions". The session here offers only registry auth: the context
// still goes as the request's tar body.

// buildSession is one build's running session.
type buildSession struct {
	s      *session.Session
	cancel context.CancelFunc
	done   chan error
}

// startBuildSession opens a session on the engine that answers BuildKit's
// registry requests with login's credentials (nil or "" is anonymous).
// The caller passes ID() as the build's SessionID and stops it when the
// build ends.
func (c *Client) startBuildSession(ctx context.Context, login func(ref string) string) (*buildSession, error) {
	s, err := session.NewSession(ctx, "")
	if err != nil {
		return nil, err
	}
	s.Allow(authprovider.NewDockerAuthProvider(authprovider.DockerAuthProviderConfig{
		AuthConfigProvider: authConfigs(login),
	}))
	dial := func(ctx context.Context, proto string, meta map[string][]string) (net.Conn, error) {
		return c.api.DialHijack(ctx, "/session", proto, meta)
	}
	ctx, cancel := context.WithCancel(ctx)
	bs := &buildSession{s: s, cancel: cancel, done: make(chan error, 1)}
	go func() { bs.done <- s.Run(ctx, dial) }()
	return bs, nil
}

// ID is the session's ID, for the build's SessionID.
func (b *buildSession) ID() string { return b.s.ID() }

// Stop ends the session and waits for it, returning why it couldn't run,
// if it couldn't.
func (b *buildSession) Stop() error {
	b.cancel()
	_ = b.s.Close()
	return <-b.done
}

// authConfigs answers BuildKit's requests for a registry host's
// credentials with login's, for the repository the request names.
func authConfigs(login func(ref string) string) authprovider.AuthConfigProvider {
	return func(_ context.Context, host string, scopes []string, _ authprovider.ExpireCachedAuthCheck) (types.AuthConfig, error) {
		if login == nil {
			return types.AuthConfig{}, nil
		}
		ac, err := decodeAuth(login(refFor(host, scopes)))
		if err != nil {
			return types.AuthConfig{}, err
		}
		ac.ServerAddress = host
		return ac, nil
	}
}

// anyRepo stands for every repository on a host, for a request that names
// none (a registry that wants basic auth): a login for the whole host
// covers it, one for part of it doesn't.
const anyRepo = "any"

// refFor is the image a request for host's credentials is about: host and
// the repository of its first scope ("repository:library/alpine:pull").
// BuildKit asks for Docker Hub by its API host.
func refFor(host string, scopes []string) string {
	if host == authprovider.DockerHubRegistryHost || host == "index.docker.io" {
		host = "docker.io"
	}
	repo := anyRepo
	for _, sc := range scopes {
		sc = strings.TrimPrefix(sc, "repository:")
		if i := strings.LastIndex(sc, ":"); i > 0 {
			sc = sc[:i]
		}
		if sc != "" {
			repo = sc
			break
		}
	}
	return host + "/" + repo
}

// decodeAuth reads an X-Registry-Auth header (base64url JSON, as
// registry.Login.Header writes it); "" is anonymous.
func decodeAuth(header string) (types.AuthConfig, error) {
	var ac types.AuthConfig
	if header == "" {
		return ac, nil
	}
	b, err := base64.URLEncoding.DecodeString(header)
	if err != nil {
		if b, err = base64.StdEncoding.DecodeString(header); err != nil {
			return ac, errors.New("registry login: not base64")
		}
	}
	if err := json.Unmarshal(b, &ac); err != nil {
		return ac, errors.New("registry login: not JSON")
	}
	if ac.Username == "" && ac.Password == "" && ac.Auth != "" { // BuildKit reads only username and password
		if up, err := base64.StdEncoding.DecodeString(ac.Auth); err == nil {
			ac.Username, ac.Password, _ = strings.Cut(string(up), ":")
		}
	}
	return ac, nil
}
