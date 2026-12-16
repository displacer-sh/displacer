package provision

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
	"k8s.io/client-go/kubernetes/scheme"
)

// deployManifest is the listening agent's manifest in the repository.
const deployManifest = "../../deploy/kubernetes/agent.yaml"

// kinds decodes every document of a manifest as a Kubernetes object and
// returns "Kind/name" for each, failing on one the API wouldn't take.
func kinds(t *testing.T, manifest []byte) []string {
	t.Helper()
	dec := yaml.NewDecoder(bytes.NewReader(manifest))
	var out []string
	for {
		var doc map[string]any
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("yaml: %v", err)
		}
		b, err := yaml.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		_, gvk, err := scheme.Codecs.UniversalDeserializer().Decode(b, nil, nil)
		if err != nil {
			t.Fatalf("decode %v: %v", doc["kind"], err)
		}
		name := doc["metadata"].(map[string]any)["name"]
		out = append(out, gvk.Kind+"/"+name.(string))
	}
}

func TestKubernetes_Variants_Objects(t *testing.T) {
	o := testOptions(t)
	img := "ghcr.io/displacer-sh/displacer:0.3.0"
	tests := []struct {
		name     string
		kube     Kube
		want     []string // objects that must be there
		wantNot  []string // and must not
		contains []string
	}{
		{
			name: "in-cluster builds",
			kube: Kube{Image: img},
			want: []string{"Namespace/displacer-system", "Secret/displacer-join", "Role/displacer-join",
				"Deployment/displacer-agent", "Deployment/displacer-registry"},
			wantNot:  []string{"Service/displacer-agent"},
			contains: []string{"image: " + img, "value: none", "DISPLACER_UPDATE_URL", "DISPLACER_AGENT_PROVISION: \"" + o.Credential.String() + "\"", "value: gpu-1}"},
		},
		{
			name:    "no builds",
			kube:    Kube{Image: img, NoBuilds: true},
			want:    []string{"Deployment/displacer-agent"},
			wantNot: []string{"Deployment/displacer-registry", "Service/displacer-registry", "ConfigMap/displacer-registry"},
		},
		{
			name:     "pull secret",
			kube:     Kube{Image: img, PullSecret: "displacer"},
			want:     []string{"Deployment/displacer-agent"},
			contains: []string{"imagePullSecrets: [{name: displacer}]"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := Kubernetes(o, tt.kube)
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(kinds(t, out), " ")
			for _, w := range tt.want {
				if !strings.Contains(got+" ", w+" ") {
					t.Errorf("no %s in %s", w, got)
				}
			}
			for _, w := range tt.wantNot {
				if strings.Contains(got+" ", w+" ") {
					t.Errorf("%s in %s", w, got)
				}
			}
			if tt.kube.NoBuilds && bytes.Contains(out, []byte("buildkit")) {
				t.Error("a manifest with no builds mentions buildkit")
			}
			for _, c := range tt.contains {
				if !bytes.Contains(out, []byte(c)) {
					t.Errorf("manifest lacks %q", c)
				}
			}
		})
	}
}

func TestKubernetes_BadOptions_Refused(t *testing.T) {
	ed := func(f func(*Options, *Kube)) (Options, Kube) {
		o, k := testOptions(t), Kube{Image: "ghcr.io/displacer-sh/displacer:0.3.0"}
		f(&o, &k)
		return o, k
	}
	tests := []struct {
		name string
		f    func(*Options, *Kube)
	}{
		{"bad name", func(o *Options, _ *Kube) { o.Name = "-x" }},
		{"no hub", func(o *Options, _ *Kube) { o.Hub = "" }},
		{"no image", func(_ *Options, k *Kube) { k.Image = "" }},
		{"pull secret with YAML", func(_ *Options, k *Kube) { k.PullSecret = "a}, {name: b" }},
		{"image with YAML", func(_ *Options, k *Kube) { k.Image = "x}\n  evil: true" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, k := ed(tt.f)
			if _, err := Kubernetes(o, k); err == nil {
				t.Error("Kubernetes = nil error, want refused")
			}
		})
	}
}

func TestReleaseImage_Versions_PublishedOrRefused(t *testing.T) {
	tests := []struct {
		version, want string
	}{
		{"0.2.1", AgentImage + ":0.2.1"},
		{"0.2.1-dev.1+gcae8135", ""},
		{"dev", ""},
	}
	for _, tt := range tests {
		got, err := ReleaseImage(tt.version)
		if got != tt.want || (tt.want == "") != (err != nil) {
			t.Errorf("ReleaseImage(%q) = %q, %v; want %q", tt.version, got, err, tt.want)
		}
	}
}

// The listening manifest in deploy/kubernetes comes from the same template.
func TestListeningManifest_DeployFile_Current(t *testing.T) {
	out, err := ListeningManifest(AgentImage + ":latest")
	if err != nil {
		t.Fatal(err)
	}
	kinds(t, out)
	path := filepath.FromSlash(deployManifest)
	if *update {
		if err := os.WriteFile(path, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, want) {
		t.Errorf("%s is out of date: go test ./internal/provision -update", deployManifest)
	}
}
