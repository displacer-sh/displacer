package datastore

import (
	"strings"
	"testing"
)

func TestImageRepo_Refs_Repository(t *testing.T) {
	t.Parallel()
	tests := []struct{ ref, want string }{
		{"mysql", "mysql"},
		{"mysql:8.4", "mysql"},
		{"docker.io/library/mysql:8", "mysql"},
		{"bitnami/redis:7", "bitnami/redis"},
		{"ghcr.io/valkey-io/valkey:8@sha256:abc", "valkey-io/valkey"},
		{"localhost:5000/pg:16", "pg"},
		{"Postgres", "postgres"},
	}
	for _, tt := range tests {
		if got := ImageRepo(tt.ref); got != tt.want {
			t.Errorf("ImageRepo(%q) = %q, want %q", tt.ref, got, tt.want)
		}
	}
}

func TestJoined_Instances_SafeBoundedAndOwned(t *testing.T) {
	t.Parallel()
	tests := []struct {
		base, inst, sep string
		max             int
		want            string
	}{
		{"app", "feat-x", "_", 63, "app__feat_x"},
		{"app", "Feat/X", "-", 63, "app--feat-x"},
		{"app", "a_b", "-", 63, "app--a-b"},
	}
	for _, tt := range tests {
		got := Joined(tt.base, tt.inst, tt.sep, tt.max)
		if got != tt.want || !OwnsJoined(tt.base, got, tt.sep, tt.max) {
			t.Errorf("Joined(%q, %q, %q) = %q, owned %v", tt.base, tt.inst, tt.sep, got, OwnsJoined(tt.base, got, tt.sep, tt.max))
		}
	}
	long := Joined("app", strings.Repeat("b", 100), "_", 63)
	if len(long) != 63 || !OwnsJoined("app", long, "_", 63) {
		t.Errorf("long name %q (%d bytes)", long, len(long))
	}
	for _, n := range []string{"app", "app__", "app___x", "app__X", "app__x_kept_1", "other__x"} {
		if OwnsJoined("app", n, "_", 63) {
			t.Errorf("OwnsJoined(app, %q) = true", n)
		}
	}
}

func TestRewriteURLPath_URLs_FirstSegmentOnly(t *testing.T) {
	t.Parallel()
	schemes := []string{"mysql"}
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"mysql://u:p@db:3306/app", "mysql://u:p@db:3306/app__x", true},
		{"mysql://db/app?tls=1", "mysql://db/app__x?tls=1", true},
		{"MYSQL://db/app", "mysql://db/app__x", true},
		{"mysql://db/other", "mysql://db/other", false},
		{"postgres://db/app", "postgres://db/app", false},
		{"app", "app", false},
	}
	for _, tt := range tests {
		got, ok := RewriteURLPath(tt.in, schemes, "app", "app__x")
		if got != tt.want || ok != tt.ok {
			t.Errorf("RewriteURLPath(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}
