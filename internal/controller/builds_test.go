package controller

import (
	"errors"
	"slices"
	"testing"

	"displacer.sh/displacer/internal/compose"
)

func TestForgetParams_LiveAndOthers_Named(t *testing.T) {
	t.Parallel()
	c := &Controller{id: "demo", overlays: map[*Controller]bool{{id: "demo.running"}: true},
		proj: &compose.Project{Services: map[string]*compose.Service{
			"api": {Name: "api", Build: &compose.Build{Context: "."}},
			"db":  {Name: "db", Image: "postgres:16"},
		}}}
	p, ok := c.forgetParams([]string{"feat"}, []string{"demo", "demo.feat", "demo-x", "other"})
	if !ok {
		t.Fatal("no params for a project that builds")
	}
	if p.Prefix != "displacer-demo-" || !slices.Equal(p.Services, []string{"api"}) {
		t.Errorf("params = %+v", p)
	}
	for _, want := range []string{"displacer-demo-api:dev", "displacer-demo-feat-api:dev", "displacer-demo-running-api:dev"} {
		if !slices.Contains(p.Live, want) {
			t.Errorf("live lacks %s: %v", want, p.Live)
		}
	}
	if !slices.Equal(p.Others, []string{"displacer-demo-x-"}) {
		t.Errorf("others = %v", p.Others)
	}

	c.proj.Services["api"].Build = nil
	if _, ok := c.forgetParams(nil, nil); ok {
		t.Error("params for a project that builds nothing")
	}
}

func TestForgetUnsupported_OlderAgent_Unsupported(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err  error
		want bool
	}{
		{errors.New("forgetBuilds: not open to people here"), true},
		{errors.New("unknown method forgetBuilds"), true},
		{errors.New("image x: conflict"), false},
	}
	for _, tt := range tests {
		if got := errors.Is(forgetUnsupported(tt.err), ErrUnsupported); got != tt.want {
			t.Errorf("%v: unsupported %v, want %v", tt.err, got, tt.want)
		}
	}
	if forgetUnsupported(nil) != nil {
		t.Error("nil became an error")
	}
}
