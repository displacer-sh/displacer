package pgadmin

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSnapshot_TemplateAge_RefreshedOnlyWhenStale(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		comment     string
		wantRefresh bool
	}{
		{"fresh", fmt.Sprintf(templateComment, "app", time.Now().Unix()), false},
		{"stale", fmt.Sprintf(templateComment, "app", time.Now().Add(-2*time.Hour).Unix()), true},
		{"none", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var ran []string
			s := Server{User: "postgres", Exec: func(_ context.Context, cmd []string, _ ...string) (string, error) {
				q := cmd[len(cmd)-1]
				ran = append(ran, q)
				if strings.Contains(q, "shobj_description") {
					return tt.comment, nil
				}
				return "", nil
			}}
			tmpl, refreshed, err := s.Snapshot(context.Background(), "app", "dx_app", time.Hour)
			if err != nil || tmpl != "app_template" || refreshed != tt.wantRefresh {
				t.Fatalf("Snapshot = %q, %v, %v", tmpl, refreshed, err)
			}
			all := strings.Join(ran, "\n")
			if dumped := strings.Contains(all, "pg_dump"); dumped != tt.wantRefresh {
				t.Errorf("dumped = %v:\n%s", dumped, all)
			}
		})
	}
}

func TestQuoting_Values_Escaped(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, got, want string
	}{
		{"ident", Ident(`a"b`), `"a""b"`},
		{"literal", Literal("it's"), `'it''s'`},
		{"safe", Safe("Feat/X-1"), "feat_x_1"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s: %s, want %s", tt.name, tt.got, tt.want)
		}
	}
}
