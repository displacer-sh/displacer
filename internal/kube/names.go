package kube

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"

	"displacer.sh/displacer/internal/engine"
)

// Displacer names things its own way ("dx_1a2b3c4d5e6f.demo_web_db") and
// labels them with values Kubernetes may refuse. So every object gets a
// Kubernetes-safe name with a hash of displacer's (objName), its displacer
// labels as labels where the values are valid and as a hash where they
// aren't (labelValue), and the exact labels in an annotation (annLabels),
// which is what List and Inspect give back.

const (
	labelManaged  = "displacer.io/managed"  // "true" on every namespace displacer made
	labelWorkload = "displacer.io/workload" // hashOf(the workload's displacer name), on its object and pods
	annName       = "displacer.io/name"     // the displacer name of a workload, or a namespace's scope
	annLabels     = "displacer.io/labels"   // the displacer labels, as JSON
	mainContainer = "main"
)

// managed is the labels of an object displacer made for its own use (a
// stand-in's Service, a namespace's policy).
func managed() map[string]string {
	return map[string]string{labelManaged: "true", engine.LabelSchema: strconv.Itoa(engine.SchemaVersion)}
}

// dnsUnsafe matches runs of characters a DNS-1123 label can't hold.
var dnsUnsafe = regexp.MustCompile(`[^a-z0-9-]+`)

// hashOf returns a short stable hash of s: 16 hex digits.
func hashOf(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}

// objName returns a DNS-1123 label for displacer name s, at most maxLen
// long: prefix, then s lowercased with what Kubernetes refuses replaced,
// then s's hash.
func objName(prefix, s string, maxLen int) string {
	base := strings.Trim(dnsUnsafe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if limit := maxLen - len(prefix) - 17; len(base) > limit {
		base = strings.TrimRight(base[:limit], "-")
	}
	if base != "" {
		base += "-"
	}
	return prefix + base + hashOf(s)
}

// nsName is the namespace for scope s.
func nsName(scope string) string { return objName("displacer-", scope, 63) }

// workloadName is the Deployment or Job name for a workload. Pods add
// their own suffixes, so it stays well under 63.
func workloadName(name string) string { return objName("", name, 47) }

// labelValue is v if Kubernetes accepts it as a label value, else a hash.
func labelValue(v string) string {
	if len(validation.IsValidLabelValue(v)) == 0 {
		return v
	}
	return "x" + hashOf(v)
}

// kubeLabels is displacer's labels as Kubernetes labels: keys Kubernetes
// refuses are left to the annotation.
func kubeLabels(displacer map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range engine.Stamp(displacer) {
		if len(validation.IsQualifiedName(k)) == 0 {
			out[k] = labelValue(v)
		}
	}
	return out
}

// selector is a label selector for displacer's "key=value" filters.
func selector(filters []string, extra ...string) (string, error) {
	var parts []string
	for _, f := range filters {
		k, v, ok := strings.Cut(f, "=")
		if !ok || len(validation.IsQualifiedName(k)) > 0 {
			return "", fmt.Errorf("label filter %q: want key=value with a valid key", f)
		}
		parts = append(parts, k+"="+labelValue(v))
	}
	return strings.Join(append(parts, extra...), ","), nil
}

// annotate is the annotations that keep displacer's name and labels exactly.
func annotate(name string, labels map[string]string) map[string]string {
	b, _ := json.Marshal(engine.Stamp(labels))
	return map[string]string{annName: name, annLabels: string(b)}
}

// displacerLabels reads the labels annotate kept.
func displacerLabels(ann map[string]string) map[string]string {
	out := map[string]string{}
	_ = json.Unmarshal([]byte(ann[annLabels]), &out)
	return out
}

// checkAlias refuses a service name Kubernetes can't use for a Service.
func checkAlias(alias string) error {
	if errs := validation.IsDNS1035Label(alias); len(errs) > 0 {
		return fmt.Errorf("service name %q can't be a Kubernetes Service name: %s", alias, strings.Join(errs, "; "))
	}
	return nil
}
