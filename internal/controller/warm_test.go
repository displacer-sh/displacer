package controller

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
)

func TestBaseImages_Dockerfiles_RegistryImagesInOrder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, dockerfile string
		want             []string
	}{
		{"one", "FROM python:3.13-alpine\nCOPY app.py /app.py\n", []string{"python:3.13-alpine"}},
		{"lowercase, flags and comments", "# syntax=docker/dockerfile:1\nfrom --platform=linux/amd64 golang:1.27 as build\n", []string{"golang:1.27"}},
		{"stages are not images", "FROM golang:1.27 AS build\nRUN go build\nFROM build AS test\nFROM gcr.io/distroless/static\nCOPY --from=build /x /x\n",
			[]string{"golang:1.27", "gcr.io/distroless/static"}},
		{"scratch and repeats", "FROM alpine:3 AS a\nFROM alpine:3\nFROM scratch\n", []string{"alpine:3"}},
		{"args with defaults", "ARG GO=1.27\nARG BASE\nFROM golang:${GO}\nFROM ${BASE}\nFROM node:${NODE:-22}\n", []string{"golang:1.27", "node:22"}},
		{"continued line", "FROM \\\n  redis:7\n", []string{"redis:7"}},
		{"no FROM", "RUN true\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BaseImages(tt.dockerfile); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("BaseImages = %q, want %q", got, tt.want)
			}
		})
	}
}

// warmSetup is moveSetup plus web, built from a Dockerfile on python.
func warmSetup(t *testing.T) (*Controller, *callLog, map[string]*recNode) {
	t.Helper()
	c, log, nodes := moveSetup(t)
	dir := filepath.Join(c.proj.Dir, "web")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM python:3.13-alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.proj.Services["web"] = &compose.Service{Name: "web", Build: &compose.Build{Context: dir}}
	c.placement["web"] = "laptop"
	return c, log, nodes
}

func TestRegistryImages_PulledAndBuilt_IncludesBaseImages(t *testing.T) {
	t.Parallel()
	c, _, _ := warmSetup(t)
	if got, want := c.RegistryImages(), []string{"postgres:17", "python:3.13-alpine"}; !reflect.DeepEqual(got, want) {
		t.Errorf("RegistryImages = %q, want %q", got, want)
	}
}

func TestWarmOn_RegistryImagesOnly_NeverBuilds(t *testing.T) {
	t.Parallel()
	c, log, _ := warmSetup(t)
	if err := c.WarmOn(context.Background(), "box"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"box:warm postgres:17", "box:warm python:3.13-alpine"}; !reflect.DeepEqual(log.calls, want) {
		t.Errorf("calls = %q, want %q", log.calls, want)
	}
}

func TestWarmOn_OldAgent_ErrUnsupported(t *testing.T) {
	t.Parallel()
	c, _, nodes := warmSetup(t)
	nodes["box"].noWarm = true
	if err := c.WarmOn(context.Background(), "box"); err == nil || !strings.Contains(err.Error(), ErrUnsupported.Error()) {
		t.Errorf("err = %v, want ErrUnsupported", err)
	}
}

func TestPlace_ImageWarmedOrNot_SaysWhetherItPulled(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		has       bool
		noWarm    bool
		wantEvent string
		wantFirst string
	}{
		{"warmed", true, false, "postgres:17 is already on box: no pull", "box:warm postgres:17"},
		{"not warmed", false, false, "pulled postgres:17 on box", "box:warm postgres:17"},
		{"agent predates warming", false, true, "", "box:image postgres:17"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, log, nodes := moveSetup(t)
			nodes["box"].has = map[string]bool{"postgres:17": tt.has}
			nodes["box"].noWarm = tt.noWarm
			if _, err := c.Place(context.Background(), "db", "box"); err != nil {
				t.Fatal(err)
			}
			if log.calls[0] != tt.wantFirst {
				t.Errorf("first call %q, want %q", log.calls[0], tt.wantFirst)
			}
			var msgs []string
			for _, e := range c.events {
				msgs = append(msgs, e.Message)
			}
			found := slices.ContainsFunc(msgs, func(m string) bool { return tt.wantEvent != "" && strings.Contains(m, tt.wantEvent) })
			if tt.wantEvent != "" && !found {
				t.Errorf("no event %q in %q", tt.wantEvent, msgs)
			}
		})
	}
}

func TestKeepHere_ServicesElsewhere_PullsAndBuildsWhatIsMissing(t *testing.T) {
	t.Parallel()
	c, log, nodes := warmSetup(t)
	c.placement = map[string]string{"db": "box", "api": "laptop", "web": "box"}
	tag := c.imageTag(c.proj.Services["web"])
	nodes["laptop"].has = map[string]bool{}

	if got := c.missingHere(context.Background()); !reflect.DeepEqual(got, []string{"db", "web"}) {
		t.Errorf("missingHere = %q, want db and web", got)
	}
	st := c.Status(context.Background())
	for _, s := range st.Services {
		if want := s.Service != "api"; s.NotHere != want {
			t.Errorf("%s: NotHere = %v, want %v", s.Service, s.NotHere, want)
		}
	}

	log.calls = nil
	if err := c.KeepHere(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{"laptop:warm postgres:17", "laptop:warm python:3.13-alpine", "laptop:build " + tag}
	if got := callsTo(log, "laptop"); !reflect.DeepEqual(got, want) {
		t.Errorf("laptop calls = %q, want %q", got, want)
	}
	if got := callsTo(log, "box"); slices.ContainsFunc(got, func(c string) bool { return strings.Contains(c, "build") }) {
		t.Errorf("box built something: %q", got)
	}
}
