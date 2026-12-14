package compose

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDockerIgnore_Files_PicksTheOneBuildKitReads(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		files      map[string]string
		dockerfile string
		want       []string
	}{
		{"none", nil, "", nil},
		{"root file", map[string]string{".dockerignore": "dist\n"}, "", []string{"dist", "!Dockerfile", "!.dockerignore"}},
		{
			"dockerfile's own wins",
			map[string]string{".dockerignore": "dist\n", "apps/web/Dockerfile.dockerignore": "*\n!apps/web\n"},
			"apps/web/Dockerfile",
			[]string{"*", "!apps/web", "!apps/web/Dockerfile", "!apps/web/Dockerfile.dockerignore"},
		},
		{
			"other dockerfile falls back to root",
			map[string]string{".dockerignore": "dist\n", "apps/web/Dockerfile.dockerignore": "*\n"},
			"apps/api/Dockerfile",
			[]string{"dist", "!apps/api/Dockerfile", "!.dockerignore"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range tt.files {
				p := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := DockerIgnore(dir, tt.dockerfile)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("DockerIgnore() = %q, want %q", got, tt.want)
			}
		})
	}
}
