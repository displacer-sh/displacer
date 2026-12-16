package kube

import (
	"context"
	"errors"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// ForgetSecretKey deletes key from the Secret named secret in the agent's
// namespace. The agent does this to its spent join credential once it is
// in a team, so the Secret that `displacer machine new --format
// kubernetes` made no longer holds it. A Secret or key that is already
// gone is not an error.
func ForgetSecretKey(ctx context.Context, o Options, secret, key string) error {
	ns := agentNamespace(o)
	if ns == "" {
		return errors.New("kubernetes: the agent's namespace is unknown (DISPLACER_K8S_NAMESPACE)")
	}
	var cfg *rest.Config
	var err error
	if o.Kubeconfig == "" {
		cfg, err = rest.InClusterConfig()
	} else {
		cfg, err = clientcmd.BuildConfigFromFlags("", o.Kubeconfig)
	}
	if err != nil {
		return fmt.Errorf("kubernetes: %w", err)
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return fmt.Errorf("kubernetes: %w", err)
	}
	return forgetSecretKey(ctx, cs, ns, secret, key)
}

// forgetSecretKey is ForgetSecretKey on a given clientset.
func forgetSecretKey(ctx context.Context, cs kubernetes.Interface, ns, secret, key string) error {
	s, err := cs.CoreV1().Secrets(ns).Get(ctx, secret, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, ok := s.Data[key]; !ok {
		return nil
	}
	// Only this key goes. A Secret's keys can't hold ~ or /, so the key
	// is its own JSON pointer.
	patch := fmt.Sprintf(`[{"op":"remove","path":"/data/%s"}]`, key)
	_, err = cs.CoreV1().Secrets(ns).Patch(ctx, secret, types.JSONPatchType, []byte(patch), metav1.PatchOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}
