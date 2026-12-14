package kube

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestEnsureScope_NewNamespace_PodSecurityAndPolicy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e, cs := newTest()
	if _, err := e.EnsureScope(ctx, "dx_demo", nil); err != nil {
		t.Fatal(err)
	}
	ns, err := cs.CoreV1().Namespaces().Get(ctx, nsName("dx_demo"), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{psaEnforce: "baseline", psaWarn: "restricted", psaAudit: "restricted", labelManaged: "true"}
	for k, v := range want {
		if ns.Labels[k] != v {
			t.Errorf("label %s = %q, want %q", k, ns.Labels[k], v)
		}
	}
	checkPolicy(t, cs.NetworkingV1().NetworkPolicies(ns.Name))
}

func TestEnsureScope_OlderNamespace_Isolated(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e, cs := newTest()
	name := nsName("dx_old")
	if _, err := cs.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		Name: name, Labels: map[string]string{labelManaged: "true"}}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.EnsureScope(ctx, "dx_old", nil); err != nil {
		t.Fatal(err)
	}
	ns, err := cs.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !isolated(ns) || ns.Labels[labelManaged] != "true" {
		t.Errorf("labels = %v", ns.Labels)
	}
	checkPolicy(t, cs.NetworkingV1().NetworkPolicies(name))
	// A second call finds it isolated and changes nothing.
	if _, err := e.EnsureScope(ctx, "dx_old", nil); err != nil {
		t.Fatal(err)
	}
}

func TestEnsurePolicy_Stale_Updated(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e, cs := newTest()
	ns := nsName("dx_demo")
	stale := &networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: policyName, Namespace: ns}}
	if _, err := cs.NetworkingV1().NetworkPolicies(ns).Create(ctx, stale, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := e.ensurePolicy(ctx, ns); err != nil {
		t.Fatal(err)
	}
	checkPolicy(t, cs.NetworkingV1().NetworkPolicies(ns))
}

func TestPolicy_NoAgentNamespace_AgentAddress(t *testing.T) {
	t.Parallel()
	tests := []struct {
		addr, cidr string
	}{
		{"10.42.0.9", "10.42.0.9/32"},
		{"fd00::9", "fd00::9/128"},
	}
	for _, tt := range tests {
		e, _ := newTest()
		e.agentNS, e.addr = "", tt.addr
		from := e.policy("x").Spec.Ingress[0].From
		if len(from) != 2 || from[1].IPBlock == nil || from[1].IPBlock.CIDR != tt.cidr {
			t.Errorf("%s: from = %+v", tt.addr, from)
		}
	}
}

// checkPolicy wants the namespace's one policy to let in only its own pods
// and the agent's namespace (newTest's displacer-system).
func checkPolicy(t *testing.T, pols interface {
	Get(context.Context, string, metav1.GetOptions) (*networkingv1.NetworkPolicy, error)
}) {
	t.Helper()
	p, err := pols.Get(context.Background(), policyName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s := p.Spec
	if len(s.PodSelector.MatchLabels)+len(s.PodSelector.MatchExpressions) != 0 {
		t.Errorf("policy selects %v, want every pod", s.PodSelector)
	}
	if len(s.PolicyTypes) != 1 || s.PolicyTypes[0] != networkingv1.PolicyTypeIngress || len(s.Egress) != 0 {
		t.Errorf("policy types = %v, egress = %v: want ingress only", s.PolicyTypes, s.Egress)
	}
	if len(s.Ingress) != 1 || len(s.Ingress[0].Ports) != 0 || len(s.Ingress[0].From) != 2 {
		t.Fatalf("ingress = %+v", s.Ingress)
	}
	own, agent := s.Ingress[0].From[0], s.Ingress[0].From[1]
	if own.PodSelector == nil || own.NamespaceSelector != nil || own.IPBlock != nil {
		t.Errorf("first peer = %+v, want the namespace's own pods", own)
	}
	if agent.NamespaceSelector == nil || agent.PodSelector != nil || agent.IPBlock != nil ||
		agent.NamespaceSelector.MatchLabels[nsNameLabel] != "displacer-system" {
		t.Errorf("agent peer = %+v, want namespace displacer-system", agent)
	}
}
