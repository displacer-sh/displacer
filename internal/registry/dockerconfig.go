package registry

import (
	"fmt"

	"github.com/docker/cli/cli/config"
	"github.com/google/go-containerregistry/pkg/authn"
)

// hubKey is the key the docker CLI files Docker Hub's login under.
const hubKey = "https://index.docker.io/v1/"

// DockerConfig is the logins in a docker config directory: config.json's
// auths, and the credsStore and credHelpers it names, run as the docker
// CLI runs them (docker-credential-<name> on PATH). It reads the file on
// every pull, so a `docker login` takes effect at once.
type DockerConfig struct {
	// Dir holds config.json; "" is the docker CLI's own default
	// ($DOCKER_CONFIG, else ~/.docker).
	Dir string
}

// Login is the login for ref's registry, or an anonymous one when the
// config has none for it.
func (d DockerConfig) Login(ref string) (Login, error) {
	host, err := Host(ref)
	if err != nil {
		return Login{}, err
	}
	cf, err := config.Load(d.Dir)
	if err != nil {
		return Login{}, fmt.Errorf("docker config: %w", err)
	}
	key := host
	if host == "docker.io" {
		key = hubKey
	}
	ac, err := cf.GetAuthConfig(key)
	if err != nil {
		return Login{}, fmt.Errorf("docker config: login for %s: %w", host, err)
	}
	l := Login{Source: "docker config", Scope: "config", Auth: authn.AuthConfig{
		Username: ac.Username, Password: ac.Password, Auth: ac.Auth,
		IdentityToken: ac.IdentityToken, RegistryToken: ac.RegistryToken,
	}}
	if l.Anonymous() {
		return Login{}, nil
	}
	return l, nil
}
