package compose

import "displacer.sh/displacer/internal/wire"

// restartPolicy is a service's compose restart as Service.Restart keeps
// it: "" for unless-stopped and for none set, since displacer restarts a
// service that crashes unless the file says otherwise. An unknown policy
// is refused.
func restartPolicy(policy string) (string, error) {
	name, _, err := wire.ParseRestart(policy)
	if err != nil {
		return "", err
	}
	if name == wire.RestartUnlessStopped {
		return "", nil
	}
	return policy, nil
}

// RunsOnce reports whether s is done once it exits 0: a job, or a
// service whose restart policy (no, on-failure) leaves it exited then.
// Its exit 0 counts as up, and nothing starts it again until the next up
// or a move.
func (s *Service) RunsOnce() bool {
	return s.IsJob() || wire.RunsOnce(s.Restart)
}
