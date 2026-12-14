package kube

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"golang.org/x/crypto/bcrypt"
)

// The own build registry's login. registry:2 has none by default, so any
// pod in the cluster could push over an owner's build in the moment
// before its workload pins the digest. A NetworkPolicy can't close that
// on every cluster: the kubelet's pulls through the NodePort come from an
// address that depends on the network plugin. So the registry takes a
// login instead. The agent makes the password once and keeps it in its
// state, writes the registry's htpasswd as a Secret, and uses the login
// for its own calls, BuildKit's pushes and the pull secrets of workloads
// running its builds.

const (
	registryUser = "displacer"
	annLogin     = "displacer.io/login" // on the registry's pod template: which login it was started with
)

// loginSecret returns the name of the Secret holding the registry's
// htpasswd.
func loginSecret(registry string) string { return registry + "-login" }

// EnsureRegistryLogin gives the own registry its login, at the agent's
// start. The password is kept in file, made the first time. With no
// registry named it does nothing, and builds push without a login.
//
// The htpasswd Secret is written and never read, like pull secrets, since
// the agent's role can't get secrets. The registry reads htpasswd when it
// starts, so the login's hash is named on its pod template. That restarts
// the registry when the password is new and does nothing when it's the
// same.
func (e *Engine) EnsureRegistryLogin(ctx context.Context, registry, file string) error {
	if registry == "" {
		return nil
	}
	pass, err := loginPassword(file)
	if err != nil {
		return fmt.Errorf("the build registry's login: %w", err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	s := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: loginSecret(registry), Namespace: e.agentNS},
		Data:       map[string][]byte{"htpasswd": []byte(registryUser + ":" + string(hash) + "\n")},
	}
	secrets := e.cs.CoreV1().Secrets(e.agentNS)
	if _, err = secrets.Create(ctx, s, metav1.CreateOptions{}); apierrors.IsAlreadyExists(err) {
		_, err = secrets.Update(ctx, s, metav1.UpdateOptions{})
	}
	if err != nil {
		return fmt.Errorf("the build registry's login: %w", err)
	}
	sum := sha256.Sum256([]byte(pass))
	patch, err := json.Marshal(map[string]any{"spec": map[string]any{"template": map[string]any{
		"metadata": map[string]any{"annotations": map[string]string{annLogin: hex.EncodeToString(sum[:6])}}}}})
	if err != nil {
		return err
	}
	if _, err := e.cs.AppsV1().Deployments(e.agentNS).Patch(ctx, registry, types.StrategicMergePatchType, patch, metav1.PatchOptions{}); err != nil {
		return fmt.Errorf("the build registry %s: %w", registry, err)
	}
	e.build.setAuth(registryAuth(registryUser, pass))
	return nil
}

// loginPassword returns the password kept in file, made the first time.
func loginPassword(file string) (string, error) {
	b, err := os.ReadFile(file)
	if err == nil {
		if p := strings.TrimSpace(string(b)); p != "" {
			return p, nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	p := hex.EncodeToString(raw)
	if err := os.WriteFile(file, []byte(p+"\n"), 0o600); err != nil {
		return "", err
	}
	return p, nil
}

// registryAuth returns an X-Registry-Auth header for user and pass.
func registryAuth(user, pass string) string {
	b, _ := json.Marshal(dockerAuth{Username: user, Password: pass})
	return base64.URLEncoding.EncodeToString(b)
}
