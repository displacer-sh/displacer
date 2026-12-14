package kube

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Every namespace displacer makes is fenced off from the rest of the
// cluster, so an owner's instance can't reach another's and a pod can't
// take the node:
//
//   - Pod Security admission enforces baseline: no privileged pods, host
//     namespaces, host paths or added capabilities, whatever the agent
//     asks. It warns and audits at restricted, which most images don't
//     meet (they run as root).
//
//   - A NetworkPolicy lets in traffic only from pods in the namespace and
//     from the agent, which connects to every pod a laptop or another
//     node reaches. Egress stays open: stand-ins forward to the agent, and
//     services call the internet.
//
// The cluster enforces both, so neither depends on the agent's code.

const (
	psaEnforce = "pod-security.kubernetes.io/enforce"
	psaWarn    = "pod-security.kubernetes.io/warn"
	psaAudit   = "pod-security.kubernetes.io/audit"
	psaVersion = "-version"

	enforceLevel = "baseline"
	warnLevel    = "restricted"

	// policyName is the NetworkPolicy in each namespace.
	policyName = "displacer-isolate"
	// nsNameLabel is the label the API server puts on every namespace.
	nsNameLabel = "kubernetes.io/metadata.name"

	// saNamespaceFile holds the agent pod's namespace, in the cluster.
	saNamespaceFile = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"
)

// podSecurity returns the Pod Security labels of a displacer namespace.
func podSecurity() map[string]string {
	return map[string]string{
		psaEnforce: enforceLevel, psaEnforce + psaVersion: "latest",
		psaWarn: warnLevel, psaWarn + psaVersion: "latest",
		psaAudit: warnLevel, psaAudit + psaVersion: "latest",
	}
}

// isolated reports whether ns already carries the labels isolate sets.
func isolated(ns *corev1.Namespace) bool {
	for k, v := range podSecurity() {
		if ns.Labels[k] != v {
			return false
		}
	}
	return true
}

// isolate labels an existing namespace for Pod Security and makes its
// NetworkPolicy: a namespace made by an older agent gets them on its
// next use.
func (e *Engine) isolate(ctx context.Context, ns string) error {
	if err := e.ensurePolicy(ctx, ns); err != nil {
		return err
	}
	patch, _ := json.Marshal(map[string]any{"metadata": map[string]any{"labels": podSecurity()}})
	_, err := e.cs.CoreV1().Namespaces().Patch(ctx, ns, types.MergePatchType, patch, metav1.PatchOptions{})
	return err
}

// ensurePolicy makes ns's NetworkPolicy, or brings it up to date.
func (e *Engine) ensurePolicy(ctx context.Context, ns string) error {
	want := e.policy(ns)
	pols := e.cs.NetworkingV1().NetworkPolicies(ns)
	_, err := pols.Create(ctx, want, metav1.CreateOptions{})
	if !apierrors.IsAlreadyExists(err) {
		return err
	}
	cur, err := pols.Get(ctx, policyName, metav1.GetOptions{})
	if err != nil {
		return err
	}
	cur.Labels, cur.Spec = want.Labels, want.Spec
	_, err = pols.Update(ctx, cur, metav1.UpdateOptions{})
	return err
}

// policy returns ns's NetworkPolicy: every pod in it takes connections from
// the namespace's own pods and from the agent, and from nothing else.
func (e *Engine) policy(ns string) *networkingv1.NetworkPolicy {
	return &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: policyName, Namespace: ns,
			Labels: managed()},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			Ingress: []networkingv1.NetworkPolicyIngressRule{{From: []networkingv1.NetworkPolicyPeer{
				{PodSelector: &metav1.LabelSelector{}},
				e.agentPeer(),
			}}},
		},
	}
}

// agentPeer returns where the agent's connections come from: its
// namespace, or its pod address when the agent runs outside the cluster (a
// kubeconfig) and has none.
func (e *Engine) agentPeer() networkingv1.NetworkPolicyPeer {
	if e.agentNS != "" {
		return networkingv1.NetworkPolicyPeer{NamespaceSelector: &metav1.LabelSelector{
			MatchLabels: map[string]string{nsNameLabel: e.agentNS}}}
	}
	bits := "/32"
	if strings.Contains(e.addr, ":") {
		bits = "/128"
	}
	return networkingv1.NetworkPolicyPeer{IPBlock: &networkingv1.IPBlock{CIDR: e.addr + bits}}
}

// agentNamespace returns the namespace the agent runs in: o's, else its
// service account's when it runs in the cluster.
func agentNamespace(o Options) string {
	if o.Namespace != "" || o.Kubeconfig != "" {
		return o.Namespace
	}
	b, err := os.ReadFile(saNamespaceFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
