package kube

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TestEngine_EnsureRegistryLogin_WhileBuilding_NoRace sets the own
// registry's login while builds read it. Run with -race.
func TestEngine_EnsureRegistryLogin_WhileBuilding_NoRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e, cs := newTest()
	e.build = buildOptionsOf(Options{PushRegistry: "reg:5000"})
	reg := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "displacer-registry", Namespace: "displacer-system"}}
	if _, err := cs.AppsV1().Deployments("displacer-system").Create(ctx, reg, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			_, _ = e.build.targetOf("", "")
			select {
			case <-done:
				return
			default:
			}
		}
	})
	err := e.EnsureRegistryLogin(ctx, "displacer-registry", filepath.Join(t.TempDir(), "login"))
	close(done)
	wg.Wait()
	if err != nil {
		t.Fatal(err)
	}
}
