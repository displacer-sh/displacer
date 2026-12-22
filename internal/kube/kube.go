package kube

import (
	"context"
	"fmt"
	"slices"
	"sync"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"displacer.sh/displacer/internal/engine"
)

// Options configure an Engine.
type Options struct {
	// Kubeconfig is a kubeconfig file; "" uses the agent pod's own
	// service account (in-cluster).
	Kubeconfig string
	// AgentAddr is the address pods reach the agent at: its pod IP. The
	// agent listens there for stand-ins.
	AgentAddr string
	// Namespace is the agent's own namespace, which each instance's
	// NetworkPolicy lets in. "" is its service account's namespace in the
	// cluster, else (a kubeconfig) only AgentAddr is let in.
	Namespace string
	// HelperImage runs the pods that copy volumes in and out: it needs sh
	// and tar (the proxy image).
	HelperImage string
	// VolumeSize is the size a volume's claim asks for when the compose
	// file names none (x-displacer.size) and nothing is copied in: also
	// the least a copied-in volume gets. "" is 10Gi.
	VolumeSize string
	// StorageClass is the claims' storage class; "" is the cluster's
	// default.
	StorageClass string
	// BuildKit is the buildkitd that builds images ("tcp://127.0.0.1:1234",
	// a sidecar); "" is no builds.
	BuildKit string
	// PushRegistry is the registry host built images are pushed to, as the
	// agent and BuildKit reach it. PullRegistry is the same registry as the
	// cluster's nodes reach it ("" is PushRegistry). InsecureRegistry
	// pushes over plain HTTP.
	PushRegistry     string
	PullRegistry     string
	InsecureRegistry bool
	// Replaced is a file recording builds this agent pushed to team
	// registries that a newer push replaced, so a later prune pass can
	// delete them. "" keeps the record in memory only.
	Replaced string
	// Cluster names this cluster in the keep tags it puts on team builds:
	// the agent's identity, short. "" writes unnamed ones.
	Cluster string
}

// Engine runs workloads on a cluster.
type Engine struct {
	cs   kubernetes.Interface
	rest *rest.Config // for exec; nil in tests
	addr string
	// agentNS is the agent's namespace, let in by every NetworkPolicy.
	agentNS string
	vol     volumeOptions
	srcPods sync.Map // a synced source's volume name to its last sourcePod
	build   buildOptions
	books   buildBook
	// replaced is the record of team builds: pushed, replaced and kept.
	replaced  replacedBook
	githubAPI string // GitHub's REST API, for GHCR's deletes
	cluster   string // Options.Cluster
}

var _ engine.Engine = (*Engine)(nil)

// New returns an Engine connected to the cluster o names.
func New(o Options) (*Engine, error) {
	if o.AgentAddr == "" {
		return nil, fmt.Errorf("kubernetes: the agent's pod address is needed (DISPLACER_K8S_POD_IP)")
	}
	var cfg *rest.Config
	var err error
	if o.Kubeconfig == "" {
		cfg, err = rest.InClusterConfig()
	} else {
		cfg, err = clientcmd.BuildConfigFromFlags("", o.Kubeconfig)
	}
	if err != nil {
		return nil, fmt.Errorf("kubernetes: %w", err)
	}
	cfg.WarningHandler = rest.NoWarnings{} // "SessionAffinity is ignored for headless services"
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("kubernetes: %w", err)
	}
	vol, err := volumeOptionsOf(o)
	if err != nil {
		return nil, err
	}
	return &Engine{cs: cs, rest: cfg, addr: o.AgentAddr, agentNS: agentNamespace(o), vol: vol, build: buildOptionsOf(o), books: newBuildBook(),
		replaced: replacedBook{path: o.Replaced}, githubAPI: githubAPI, cluster: o.Cluster}, nil
}

// newWith returns an Engine on a given clientset, for tests.
func newWith(cs kubernetes.Interface, addr string) *Engine {
	vol, _ := volumeOptionsOf(Options{})
	return &Engine{cs: cs, addr: addr, agentNS: "displacer-system", vol: vol, books: newBuildBook(), githubAPI: githubAPI}
}

// Kind names this engine: "kubernetes".
func (e *Engine) Kind() string { return "kubernetes" }

// Caps reports what this engine can do: volumes move and take sizes,
// builds run once BuildKit is set, and some compose attributes have no
// equivalent in a pod (podoptions.go).
func (e *Engine) Caps() engine.Caps {
	b := e.build.buildkit != ""
	return engine.Caps{VolumeMoves: true, SizedVolumes: true, Build: b, LocalImages: b, SyncedSource: true,
		Unsupported: slices.Clone(unsupported)}
}

// Ping checks the agent can reach the API server.
func (e *Engine) Ping(ctx context.Context) error {
	_, err := e.cs.Discovery().ServerVersion()
	return err
}

// Info adds up the cluster's nodes' allocatable CPU and memory, names
// the cloud from the first node's provider ID, and names the nodes'
// architecture when they all share one.
func (e *Engine) Info(ctx context.Context) (engine.Info, error) {
	nodes, err := e.cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return engine.Info{}, err
	}
	var in engine.Info
	mixed := false
	for i, n := range nodes.Items {
		in.CPUs += int(n.Status.Allocatable.Cpu().Value())
		in.MemTotal += uint64(max(n.Status.Allocatable.Memory().Value(), 0))
		if in.Provider == "" {
			in.Provider = providerOf(n.Spec.ProviderID)
		}
		if a := n.Status.NodeInfo.Architecture; i == 0 {
			in.Arch = a
		} else if a != in.Arch {
			mixed = true
		}
	}
	if mixed {
		in.Arch = ""
	}
	return in, nil
}

// ID returns the kube-system namespace's UID, which is unique to the
// cluster.
func (e *Engine) ID(ctx context.Context) (string, error) {
	ns, err := e.cs.CoreV1().Namespaces().Get(ctx, "kube-system", metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	return string(ns.UID), nil
}

// DiskUsed reports 0: the cluster's nodes own their disks.
func (e *Engine) DiskUsed(context.Context) (uint64, error) { return 0, nil }

// The kubelet pulls images, so every image counts as present and displacer
// never pulls or prunes them here.

// Image reports every image as present, with nothing known about it.
func (e *Engine) Image(context.Context, string) (engine.ImageInfo, error) {
	return engine.ImageInfo{}, nil
}

// PullImage does nothing: the kubelet pulls.
func (e *Engine) PullImage(context.Context, string, string, string) error { return nil }

// EnsureImage does nothing: the kubelet pulls.
func (e *Engine) EnsureImage(context.Context, string) error { return nil }

// ImagesInUse reports none, so nothing is ever pruned as unused.
func (e *Engine) ImagesInUse(context.Context) (map[string]bool, error) { return map[string]bool{}, nil }
