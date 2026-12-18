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
	if got := p.Services["migrate"].Healthy; !slices.Equal(got, []string{"db"}) {
		t.Errorf("migrate's Healthy = %v, want [db]", got)
	}
	if got := p.Services["server"].Healthy; got != nil {
		t.Errorf("server's Healthy = %v, want none: service_started and jobs aren't health", got)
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

// A volume a job prepares (a chown of a server's state) is mounted on the
// services that wait on it without Docker's copy-up, which would put an
// empty volume back to root's; other volumes keep it, and compose's own
// volume.nocopy is applied.
func TestLoad_JobPreparesVolume_MountedNoCopy(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  state:
    image: busybox
    command: ["chown", "-R", "65532:65532", "/var/lib/app"]
    volumes: [appstate:/var/lib/app]
  server:
    image: app
    depends_on:
      state: {condition: service_completed_successfully}
      db: {condition: service_started}
    volumes:
      - appstate:/var/lib/app
      - cache:/cache
      - /etc/hosts:/etc/app/hosts:ro
  db:
    image: postgres
    volumes:
      - type: volume
        source: dbdata
        target: /var/lib/postgresql/data
        volume: {nocopy: true}
  other:
    image: app
    depends_on: [state]
    volumes: [appstate:/var/lib/app]
volumes: {appstate: {}, cache: {}, dbdata: {}}
`)
	tests := []struct {
		svc, target string
		want        bool
	}{
		{"server", "/var/lib/app", true}, // the job's volume
		{"server", "/cache", false},
		{"server", "/etc/app/hosts", false},      // a bind mount
		{"state", "/var/lib/app", false},         // the job itself
		{"db", "/var/lib/postgresql/data", true}, // volume.nocopy
		{"other", "/var/lib/app", false},         // waits only for it to start
	}
	for _, tt := range tests {
		t.Run(tt.svc+tt.target, func(t *testing.T) {
			found := false
			for _, v := range p.Services[tt.svc].Volumes {
				if v.Target == tt.target {
					found = true
					if v.NoCopy != tt.want {
						t.Errorf("NoCopy %v, want %v", v.NoCopy, tt.want)
					}
				}
			}
			if !found {
				t.Errorf("no volume at %s", tt.target)
			}
		})
	}
}
