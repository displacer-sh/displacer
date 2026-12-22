package kube

import (
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/utils/ptr"

	"displacer.sh/displacer/internal/engine"
)

func TestSourceInit_ServiceWithSources_OwnsThemAndSharesTheirNode(t *testing.T) {
	e := &Engine{vol: volumeOptions{helper: "helper:1"}}
	s := engine.Spec{Name: "app", Image: "node:22", User: "1000",
		Binds:   []string{"data:/data", "dx_p_app_src0:/app:nocopy"},
		Sources: []string{"dx_p_app_src0"}}
	pod, err := podSpec(s)
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{}
	e.sourceInit(&pod, labels, s)

	var names []string
	for _, c := range pod.InitContainers {
		names = append(names, c.Name)
	}
	if want := []string{"dx-source-bin", "dx-source-whoami", "dx-source-own-1"}; !slices.Equal(names, want) {
		t.Fatalf("init containers = %v, want %v", names, want)
	}
	who := pod.InitContainers[1]
	if who.Image != "node:22" || who.SecurityContext == nil || *who.SecurityContext.RunAsUser != 1000 {
		t.Errorf("whoami runs %s as %+v, want the service's image and user", who.Image, who.SecurityContext)
	}
	own := pod.InitContainers[2]
	if own.Image != "helper:1" || *own.SecurityContext.RunAsUser != 0 || own.VolumeMounts[1].Name != "v1" {
		t.Errorf("own = %+v, want the helper as root on the copy's pod volume v1", own)
	}
	if labels[sourceLabel("dx_p_app_src0")] != "true" {
		t.Errorf("pod labels = %v, want the copy's label", labels)
	}
	terms := pod.Affinity.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution
	if len(terms) != 1 || terms[0].LabelSelector.MatchExpressions[0].Key != sourceLabel("dx_p_app_src0") {
		t.Errorf("affinity = %+v, want one term on the copy's label", terms)
	}
}

func TestSourceInit_NoSources_LeavesThePodAlone(t *testing.T) {
	e := &Engine{vol: volumeOptions{helper: "helper:1"}}
	pod := corev1.PodSpec{Containers: []corev1.Container{{Name: mainContainer}},
		TerminationGracePeriodSeconds: ptr.To[int64](10)}
	e.sourceInit(&pod, map[string]string{}, engine.Spec{Binds: []string{"data:/data"}})
	if len(pod.InitContainers) != 0 || pod.Affinity != nil || len(pod.Volumes) != 0 {
		t.Errorf("pod = %+v, want it unchanged", pod)
	}
}
