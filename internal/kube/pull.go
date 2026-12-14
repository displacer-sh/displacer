package kube

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/distribution/reference"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"displacer.sh/displacer/internal/engine"
)

// Pulls from private registries. The kubelet pulls, so the login node
// found for an image (Spec.PullAuth: the team's registry environment or
// the agent's own docker config) goes to it as a pull secret in the
// workload's namespace.
//
// A node's image cache is shared by every namespace, so an image one
// owner pulled with a login would run for another owner who has none.
// Registry images therefore pull with the Always policy: the kubelet asks
// the registry with this pod's own credentials every time it starts one
// (a manifest HEAD, which Docker Hub doesn't count as a pull), and reuses
// the layers it has. Built images are pinned by digest in displacer's own
// registry, and no one may name that registry in a compose file.

const labelPull = "displacer.io/pull" // on the pull secrets displacer makes

// dockerAuth is Docker's X-Registry-Auth, as registry.Login.Header writes it.
type dockerAuth struct {
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	Auth          string `json:"auth,omitempty"`
	IdentityToken string `json:"identitytoken,omitempty"`
	RegistryToken string `json:"registrytoken,omitempty"`
}

// pullSecret makes or updates the pull secret for image's login in ns
// and returns its name, or "" when the pull is anonymous.
//
// The secret is written and never read. The agent's role may create and
// update secrets but not get them, or it could read every secret in the
// cluster. An update without a resourceVersion replaces it outright, which
// is what a rotated login wants.
func (e *Engine) pullSecret(ctx context.Context, ns, image, header string) (string, error) {
	if header == "" {
		return "", nil
	}
	cfg, host, err := dockerConfigJSON(image, header)
	if err != nil {
		return "", err
	}
	name := objName("pull-", host, 63)
	s := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{labelPull: "true", engine.LabelSchema: strconv.Itoa(engine.SchemaVersion)}},
		Type:       corev1.SecretTypeDockerConfigJson,
		Data:       map[string][]byte{corev1.DockerConfigJsonKey: cfg},
	}
	secrets := e.cs.CoreV1().Secrets(ns)
	_, err = secrets.Create(ctx, s, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		_, err = secrets.Update(ctx, s, metav1.UpdateOptions{})
	}
	if err != nil {
		return "", fmt.Errorf("pull secret for %s: %w", host, err)
	}
	return name, nil
}

// dockerConfigJSON returns a .dockerconfigjson holding header's login for
// image's registry, and that registry's host.
func dockerConfigJSON(image, header string) ([]byte, string, error) {
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return nil, "", fmt.Errorf("image %q: %w", image, err)
	}
	host := reference.Domain(named)
	user, pass, err := userPass(header)
	if err != nil {
		return nil, "", fmt.Errorf("the registry login for %s: %w", host, err)
	}
	auth := base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
	key := host
	if host == "docker.io" {
		key = "https://index.docker.io/v1/" // what the kubelet matches Docker Hub by
	}
	b, err := json.Marshal(map[string]any{"auths": map[string]any{key: map[string]string{"auth": auth}}})
	return b, host, err
}

// userPass returns the username and password in an X-Registry-Auth header.
// An identity or registry token is the docker CLI's own: neither the
// kubelet nor BuildKit's push takes one.
func userPass(header string) (user, pass string, err error) {
	raw, err := base64.URLEncoding.DecodeString(header)
	if err != nil {
		return "", "", err
	}
	var a dockerAuth
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", "", err
	}
	if a.Username == "" && a.Password == "" && a.Auth != "" {
		b, err := base64.StdEncoding.DecodeString(a.Auth)
		if err != nil {
			return "", "", err
		}
		a.Username, a.Password, _ = strings.Cut(string(b), ":")
	}
	if a.Username == "" && a.Password == "" {
		return "", "", fmt.Errorf("it's a token Kubernetes can't use; give it a username and password")
	}
	return a.Username, a.Password, nil
}

// checkImage refuses a registry image that names displacer's own registry:
// builds there belong to their owners and run only as built (Spec.Built).
func (e *Engine) checkImage(s engine.Spec) error {
	if s.Built {
		return nil
	}
	for _, r := range []string{e.build.push, e.build.pull} {
		if r != "" && strings.HasPrefix(s.Image, r+"/") {
			return fmt.Errorf("%s: image %s is in displacer's build registry, which only its own builds may use", s.Name, s.Image)
		}
	}
	return nil
}
