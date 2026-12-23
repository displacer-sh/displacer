package pgadmin

import (
	"context"
	"errors"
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
				q := strings.Join(cmd, " ")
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

// A snapshot is closed only while it's copied, and reopened if the copy
// fails. A template displacer didn't make keeps its sessions.
func TestCreate_FromTemplate_ClosesOnlyItsOwnSnapshots(t *testing.T) {
	t.Parallel()
	const closed, opened = "ALLOW_CONNECTIONS false", "ALLOW_CONNECTIONS true"
	ours := fmt.Sprintf(templateComment, "app", time.Now().Unix())
	tests := []struct {
		name, template, comment string
		fail                    bool
		want                    []string // in this order
		never                   []string
	}{
		{"snapshot", "app_template", ours, false, []string{closed, "pg_terminate_backend", "CREATE DATABASE", opened}, nil},
		{"snapshot, copy fails", "app_template", ours, true, []string{closed, "CREATE DATABASE", opened}, nil},
		{"someone's own template", "app_template", "seeded by hand", false, []string{"CREATE DATABASE"}, []string{"ALLOW_CONNECTIONS", "pg_terminate_backend"}},
		{"no template", "", ours, false, []string{"CREATE DATABASE"}, []string{"ALLOW_CONNECTIONS", "pg_terminate_backend"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var ran strings.Builder
			s := Server{User: "postgres", Exec: func(_ context.Context, cmd []string, _ ...string) (string, error) {
				q := strings.Join(cmd, " ")
				ran.WriteString(q + "\n")
				switch {
				case strings.Contains(q, "shobj_description"):
					return tt.comment, nil
				case strings.Contains(q, "server_version_num"):
					return "170002", nil
				case strings.Contains(q, "CREATE DATABASE") && tt.fail:
					return "", errors.New("disk full")
				}
				return "", nil
			}}
			if err := s.Create(t.Context(), "app__x", "postgres", tt.template); (err != nil) != tt.fail {
				t.Fatalf("err = %v, want failure %v", err, tt.fail)
			}
			rest := ran.String()
			for _, w := range tt.want {
				_, after, ok := strings.Cut(rest, w)
				if !ok {
					t.Fatalf("no %q in order in:\n%s", w, ran.String())
				}
				rest = after
			}
			for _, n := range tt.never {
				if strings.Contains(ran.String(), n) {
					t.Errorf("ran %q:\n%s", n, ran.String())
				}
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
