package kube

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestForgetSecretKey_Cases_RemoveOnlyThatKey(t *testing.T) {
	tests := []struct {
		name   string
		secret *corev1.Secret
		want   map[string]string // the Secret's data afterwards; nil: no Secret
	}{
		{
			name: "key there",
			secret: &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "displacer-join", Namespace: "displacer-system"},
				Data: map[string][]byte{"DISPLACER_AGENT_PROVISION": []byte("code"), "DISPLACER_HUB": []byte("hub:7443")}},
			want: map[string]string{"DISPLACER_HUB": "hub:7443"},
		},
		{
			name: "key gone already",
			secret: &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "displacer-join", Namespace: "displacer-system"},
				Data: map[string][]byte{"DISPLACER_HUB": []byte("hub:7443")}},
			want: map[string]string{"DISPLACER_HUB": "hub:7443"},
		},
		{name: "no secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := fake.NewClientset()
			if tt.secret != nil {
				cs = fake.NewClientset(tt.secret)
			}
			ctx := context.Background()
			if err := forgetSecretKey(ctx, cs, "displacer-system", "displacer-join", "DISPLACER_AGENT_PROVISION"); err != nil {
				t.Fatalf("forgetSecretKey: %v", err)
			}
			s, err := cs.CoreV1().Secrets("displacer-system").Get(ctx, "displacer-join", metav1.GetOptions{})
			if tt.want == nil {
				if err == nil {
					t.Fatalf("a Secret appeared: %v", s.Data)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]string{}
			for k, v := range s.Data {
				got[k] = string(v)
			}
			if len(got) != len(tt.want) || got["DISPLACER_HUB"] != tt.want["DISPLACER_HUB"] {
				t.Errorf("data = %v, want %v", got, tt.want)
			}
		})
	}
}
