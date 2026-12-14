package kube

import (
	"testing"

	"displacer.sh/displacer/internal/engine"
)

func TestKubeLabels_Displacer_CarryTheLabelSetVersion(t *testing.T) {
	t.Parallel()
	in := map[string]string{"io.displacer.project": "p"}
	if got := kubeLabels(in)[engine.LabelSchema]; got != "1" {
		t.Errorf("label = %q", got)
	}
	back := displacerLabels(annotate("name", in))
	if back[engine.LabelSchema] != "1" || back["io.displacer.project"] != "p" {
		t.Errorf("annotation = %v", back)
	}
	if engine.SchemaOf(back) != engine.SchemaVersion {
		t.Errorf("SchemaOf = %d", engine.SchemaOf(back))
	}
	if managed()[engine.LabelSchema] != "1" || managed()[labelManaged] != "true" {
		t.Errorf("managed = %v", managed())
	}
}
