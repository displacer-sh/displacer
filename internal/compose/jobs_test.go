package compose

import (
	"slices"
	"testing"
)

func TestLoad_CompletedSuccessfully_MarksJobs(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  state:
    image: busybox
    command: ["chown", "-R", "1:1", "/data"]
  migrate:
    image: app
    depends_on:
      state: {condition: service_completed_successfully}
      db: {condition: service_healthy}
  db:
    image: postgres
  server:
    image: app
    restart: "no"
    depends_on:
      state: {condition: service_completed_successfully}
      migrate: {condition: service_completed_successfully}
      db: {condition: service_started}
`)
	tests := []struct {
		svc        string
		wantFor    []string
		wantParent string
	}{
		{"state", []string{"migrate", "server"}, "server"}, // through migrate, a job of server
		{"migrate", []string{"server"}, "server"},
		{"db", nil, "db"},
		{"server", nil, "server"}, // restart "no" alone isn't a job
	}
	for _, tt := range tests {
		t.Run(tt.svc, func(t *testing.T) {
			s := p.Services[tt.svc]
			if !slices.Equal(s.JobFor, tt.wantFor) || s.IsJob() != (tt.wantFor != nil) {
				t.Errorf("JobFor %v, want %v", s.JobFor, tt.wantFor)
			}
			if got := p.JobParent(tt.svc); got != tt.wantParent {
				t.Errorf("JobParent %s, want %s", got, tt.wantParent)
			}
		})
	}
}

func TestJobParent_Cycle_Ends(t *testing.T) {
	t.Parallel()
	p := &Project{Services: map[string]*Service{
		"a": {Name: "a", JobFor: []string{"b"}},
		"b": {Name: "b", JobFor: []string{"a"}},
	}}
	if got := p.JobParent("a"); got != "a" && got != "b" {
		t.Errorf("JobParent %q", got)
	}
}
