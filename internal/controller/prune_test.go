package controller

import (
	"reflect"
	"strings"
	"testing"
)

func TestOrphanDatabases_Names_OnlyGoneWorktrees(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("feature-", 10)
	tests := []struct {
		name     string
		base     string
		existing []string
		live     []string
		want     []string
	}{
		{"nothing to do", "app", []string{"postgres", "app", "app_template"}, nil, nil},
		{"gone worktree", "app", []string{"app", "app__old", "app__feat_login"}, []string{"feat-login"}, []string{"app__old"}},
		{"live worktree that is down keeps it", "app", []string{"app__feat"}, []string{"feat"}, nil},
		{"shared prefix with a live instance", "app", []string{"app__feat", "app__feat_x", "app__feat_x_2"}, []string{"feat-x"},
			[]string{"app__feat", "app__feat_x_2"}},
		{"base and template never", "app", []string{"app", "app_template", "app__"}, nil, nil},
		{"other bases on the server", "app", []string{"apps__x", "ap__x", "app_x", "other__app__x", "analytics__x"}, nil, nil},
		{"a base ending in underscore", "app_", []string{"app___feat", "app__feat", "app__template"}, nil, []string{"app___feat"}},
		{"names displacer can't make", "app", []string{"app___feat", "app__Feat", "app__feat-x", "app__a b", `app__x"y`}, nil, nil},
		{"long live name kept, long gone one dropped", "app",
			[]string{OverlayDatabaseName("app", long+"a"), OverlayDatabaseName("app", long+"b")}, []string{long + "a"},
			[]string{OverlayDatabaseName("app", long+"b")}},
		{"kept aside by a copy: the person's to drop", "app", []string{"app__feat_kept_20261208_101010", "app__old"}, nil, []string{"app__old"}},
		{"mixed-case base", "App", []string{"App", "App__x", "app__x"}, nil, []string{"App__x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := OrphanDatabases(tt.base, tt.existing, tt.live); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
