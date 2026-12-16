package provision

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"displacer.sh/displacer/internal/selfupdate"
	"displacer.sh/displacer/internal/trust"
)

// FormatKubernetes is a manifest for `kubectl apply`: an agent that runs
// services in the cluster it's applied to.
const FormatKubernetes = "kubernetes"

// ReleaseChannel is the public releases' manifest. A cluster's agent
// checks it so `displacer ps --all` and the app can say when a newer
// release is out. It never installs one: its image is what you deploy.
const ReleaseChannel = "https://github.com/displacer-sh/displacer/releases/latest/download/manifest.json"

// AgentImage is where releases publish the agent's container image, one
// tag per version.
const AgentImage = "ghcr.io/displacer-sh/displacer"

// releaseVersion is a version a release is tagged with, so an image of it
// was published.
var releaseVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// imageRef is what an image reference may hold: no spaces, quotes or YAML.
var imageRef = regexp.MustCompile(`^[a-z0-9][a-zA-Z0-9._/:@+-]*$`)

// secretName is a Kubernetes object name (RFC 1123 subdomain).
var secretName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

// ReleaseImage is the published agent image for version, or an error
// saying to name one when version was never released (a dev build).
func ReleaseImage(version string) (string, error) {
	if !releaseVersion.MatchString(version) {
		return "", fmt.Errorf("displacer %s has no published image: pass --image with one you built (deploy/kubernetes/Dockerfile)", version)
	}
	return AgentImage + ":" + version, nil
}

// Kube is what a cluster's manifest says beyond Options.
type Kube struct {
	// Image is the agent's container image.
	Image string
	// NoBuilds leaves out the BuildKit sidecar and the build registry, for
	// nodes that can't run rootless BuildKit (no user namespaces, as on
	// EKS Auto Mode). Services there run from their images.
	NoBuilds bool
	// UpdateURL is the release channel the agent checks for newer
	// releases. Empty: ReleaseChannel.
	UpdateURL string
	// PullSecret, if set, is a Secret in displacer-system the agent's pod
	// pulls Image with, for a private registry whose access the cluster
	// gives only to each namespace's default service account (DOKS).
	PullSecret string
}

// Kubernetes renders the manifest for an agent that joins its team through
// the hub with o's credential and runs services in the cluster it's
// applied to. Like UserData, it holds the credential in the clear.
func Kubernetes(o Options, k Kube) ([]byte, error) {
	var errs []error
	if !trust.ValidMachineName(o.Name) {
		errs = append(errs, fmt.Errorf("machine name %q is not valid", o.Name))
	}
	if o.Hub == "" {
		errs = append(errs, errors.New("no hub: a cluster's agent joins through one"))
	}
	if o.HubFingerprint != "" && !hexFingerprint.MatchString(o.HubFingerprint) {
		errs = append(errs, fmt.Errorf("hub fingerprint %q isn't 64 hex digits", o.HubFingerprint))
	}
	if !imageRef.MatchString(k.Image) {
		errs = append(errs, fmt.Errorf("image %q isn't an image reference", k.Image))
	}
	if k.PullSecret != "" && !secretName.MatchString(k.PullSecret) {
		errs = append(errs, fmt.Errorf("pull secret %q isn't a Secret's name", k.PullSecret))
	}
	if k.UpdateURL == "" {
		k.UpdateURL = ReleaseChannel
	}
	if err := selfupdate.CheckURL(k.UpdateURL); err != nil {
		errs = append(errs, fmt.Errorf("the release channel: %w", err))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	o.Team = oneLine(o.Team)
	return renderKube(kubeData{Options: o, Kube: k, Credential: o.Credential.String(),
		ExpiresText: o.Credential.Expires.UTC().Format(time.RFC3339)})
}

// ListeningManifest is deploy/kubernetes/agent.yaml: an agent named
// cluster, with image, that listens on a NodePort and prints a join code.
func ListeningManifest(image string) ([]byte, error) {
	return renderKube(kubeData{Options: Options{Name: "cluster"}, Kube: Kube{Image: image}, Listen: true})
}

// kubeData is what kubernetes.yaml reads.
type kubeData struct {
	Options
	Kube
	Credential, ExpiresText string
	// Listen makes the agent listen on a NodePort and join with a code,
	// with no hub.
	Listen bool
}

func renderKube(d kubeData) ([]byte, error) {
	out, err := render("kubernetes.yaml", d)
	return []byte(out), err
}

// yamlQuote is s as a YAML double-quoted scalar.
func yamlQuote(s string) string { return strconv.Quote(s) }
