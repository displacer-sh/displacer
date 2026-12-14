package compose

import (
	"slices"

	"github.com/compose-spec/compose-go/v2/types"
)

// Jobs. A one-shot service, such as an init container that chowns a
// volume or runs migrations, does its work and exits. Compose has no
// init-container keyword: it says a service is one-shot only through its
// dependents, with depends_on's condition: service_completed_successfully.
// displacer reads it the same way.
//
// A job runs with no restart policy, the services waiting on it start
// once it has exited 0, and an exited job is done rather than asleep or
// failed. It prepares something for the services that wait on it (most
// often a volume they share, and volumes are per node), so it runs where
// they run: it has no placement of its own, and is forked with them.
//
// restart: "no" alone doesn't make a job: it's compose's default too, so
// an unset restart can't be told from one, and a server may set it.

// markJobs fills JobFor on every service another one waits on to complete.
func markJobs(p *Project, cp *types.Project) {
	for _, sc := range cp.Services {
		for name, dep := range sc.DependsOn {
			if dep.Condition != types.ServiceConditionCompletedSuccessfully {
				continue
			}
			if s := p.Services[name]; s != nil && s.Name != sc.Name {
				s.JobFor = append(s.JobFor, sc.Name)
			}
		}
	}
	for _, s := range p.Services {
		slices.Sort(s.JobFor)
	}
}

// IsJob reports whether s is a one-shot service.
func (s *Service) IsJob() bool { return len(s.JobFor) > 0 }

// JobParent is the service job name runs beside: the first that waits on
// it, followed through jobs that wait on jobs. It's name itself for a
// service that isn't a job. It follows at most as many links as there are
// services, so a cycle of jobs can't loop forever.
func (p *Project) JobParent(name string) string {
	for range len(p.Services) {
		s := p.Services[name]
		if s == nil || !s.IsJob() {
			return name
		}
		name = s.JobFor[0]
	}
	return name
}
