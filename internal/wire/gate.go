package wire

import (
	"errors"
	"fmt"
	"strings"
)

// ErrNoFeature is wrapped by every FeatureError.
var ErrNoFeature = errors.New("that node's displacer lacks a feature")

// FeatureError is an action refused for a node because its build doesn't
// have a feature the action needs.
type FeatureError struct {
	// Node is the node that lacks the feature.
	Node string
	// Version is what that node runs.
	Version Version
	// Feature is the missing feature's name.
	Feature string
	// What, if set, is what was asked of it ("run api"); else the
	// feature's About is.
	What string
}

// Error says what the node can't do, what it runs, the release that added
// the feature, and how to update it.
func (e *FeatureError) Error() string {
	f, _ := LookupFeature(e.Feature)
	what := e.What
	if what == "" {
		what = f.About
	}
	since := f.Since
	if since == "" {
		since = "a newer build"
	}
	return fmt.Sprintf("%s can't %s: it runs %s, and that needs displacer %s or newer (feature %s); update displacer on %s (%s)",
		e.Node, what, e.Version.Describe(), since, e.Feature, e.Node, UpgradeHow)
}

// Unwrap returns ErrNoFeature, so callers can test for any FeatureError
// with errors.Is.
func (e *FeatureError) Unwrap() error { return ErrNoFeature }

// Need refuses an action that needs feature f on node, which runs v. A
// legacy node isn't refused: the caller tries the action and reads an
// "unknown method" answer, as before versions.
func Need(node string, v Version, f string) error {
	if v.Legacy() || v.Has(f) {
		return nil
	}
	return &FeatureError{Node: node, Version: v, Feature: f}
}

// Dropped is an optional setting left out of a spec because the node it
// goes to can't honor it.
type Dropped struct {
	// Setting is the setting as a person knows it: "memory and CPU limits".
	Setting string
	// Feature is the feature the node lacks.
	Feature string
}

// GateSpec is s as a node can run it, by has (whether the node has a
// feature). An optional setting it can't honor is dropped and listed, for
// the caller to warn about. A required one it lacks refuses the spec:
// the error is a FeatureError for node.
//
// A node without idle sleep also loses DependsOn, silently: depends_on
// only tells a node that sleeps services what to wake first, so a node
// that doesn't sleep them loses nothing without it. One without
// waitService loses NoWait, silently too: it waits for the service to be
// ready before it answers, which is what the caller would wait for. One
// without dependsConds loses Conditions, silently too: it waits for a
// dependency it wakes to be ready, which is at least what depends_on asks.
func GateSpec(s ServiceSpec, node string, v Version, has func(string) bool) (ServiceSpec, []Dropped, error) {
	refuse := func(feat, what string) (ServiceSpec, []Dropped, error) {
		return s, nil, &FeatureError{Node: node, Version: v, Feature: feat, What: what}
	}
	if s.Job && !has(FeatJobs) {
		return refuse(FeatJobs, "run "+s.Service+" as a one-shot job")
	}
	if s.Environment != "" && !has(FeatEnvironments) {
		return refuse(FeatEnvironments, "give "+s.Service+" environment "+s.Environment+"'s secrets")
	}
	if names := s.Run.Names(); len(names) > 0 && !has(FeatRunOptions) {
		return refuse(FeatRunOptions, "run "+s.Service+" with its "+strings.Join(names, ", "))
	}
	if s.NetworkOf != "" && !has(FeatNetworkOf) {
		return refuse(FeatNetworkOf, "run "+s.Service+" in "+s.NetworkOf+"'s network")
	}
	if s.NetworkMode != "" && !has(FeatNetworkMode) {
		return refuse(FeatNetworkMode, "run "+s.Service+" with network_mode "+s.NetworkMode)
	}
	if len(s.Secrets) > 0 && !has(FeatSecretFiles) {
		return refuse(FeatSecretFiles, "run "+s.Service+" with its file secrets")
	}
	if len(s.Sources) > 0 && !has(FeatSyncedSource) {
		return refuse(FeatSyncedSource, "run "+s.Service+" with a copy of its source")
	}
	var dropped []Dropped
	if (s.Memory != 0 || s.NanoCPUs != 0) && !has(FeatLimits) {
		s.Memory, s.NanoCPUs = 0, 0
		dropped = append(dropped, Dropped{Setting: "memory and CPU limits", Feature: FeatLimits})
	}
	if !has(FeatIdleSleep) {
		if s.Sleep != "" {
			dropped = append(dropped, Dropped{Setting: "x-displacer.sleep", Feature: FeatIdleSleep})
		}
		s.Sleep, s.DependsOn = "", nil
	}
	if len(s.DependsOn) == 0 || !has(FeatDependsConds) {
		s.Conditions = nil // it waits for each dependency to be ready, as it always has
	}
	if len(s.Aliases) > 0 && !has(FeatAliases) {
		s.Aliases = nil
		dropped = append(dropped, Dropped{Setting: "container_name", Feature: FeatAliases})
	}
	if len(s.VolumeOptions) > 0 && !has(FeatVolumeOptions) {
		s.VolumeOptions = nil
		dropped = append(dropped, Dropped{Setting: "volumes' driver and driver_opts", Feature: FeatVolumeOptions})
	}
	if h := s.Healthcheck; h != nil && (h.StartPeriod != 0 || h.StartInterval != 0) && !has(FeatHealthStart) {
		hc := *h
		hc.StartPeriod, hc.StartInterval = 0, 0
		s.Healthcheck = &hc
		dropped = append(dropped, Dropped{Setting: "healthcheck's start_period and start_interval", Feature: FeatHealthStart})
	}
	if !has(FeatWaitService) {
		s.NoWait = false // it waits as it always has: the caller asks nothing more of it
	}
	if s.Replicas > 1 && !has(FeatReplicas) {
		dropped = append(dropped, Dropped{Setting: ReplicasSetting(s.Replicas), Feature: FeatReplicas})
		s.Replicas, s.ReplicaAliases = 0, nil
	}
	if s.Restart != "" && !has(FeatRestart) {
		if RunsOnce(s.Restart) { // always is as good as unless-stopped
			dropped = append(dropped, Dropped{Setting: RestartSetting(s.Restart), Feature: FeatRestart})
		}
		s.Restart = ""
	}
	if len(s.VolumeRequests) > 0 && !has(FeatVolumeSizes) {
		s.VolumeRequests = nil
		dropped = append(dropped, Dropped{Setting: "x-displacer.size on its volumes", Feature: FeatVolumeSizes})
	}
	return s, dropped, nil
}

// ReplicasSetting names n replicas as a setting a node runs a service
// without, for DroppedNote: it runs one container instead.
func ReplicasSetting(n int) string {
	return fmt.Sprintf("deploy.replicas: %d (it runs one)", n)
}

// RestartSetting names a restart policy as a setting a node runs a
// service without, for DroppedNote: it restarts the service instead.
func RestartSetting(policy string) string {
	return fmt.Sprintf("restart: %s (it restarts it unless stopped)", policy)
}

// GateBuild refuses a build of name (a service or its tag) with args or a
// target for a node without FeatBuildArgs, by has. A legacy node is
// refused too: it would build without them.
func GateBuild(b BuildParams, name, node string, v Version, has func(string) bool) error {
	if len(b.Args) == 0 && b.Target == "" || has(FeatBuildArgs) {
		return nil
	}
	return &FeatureError{Node: node, Version: v, Feature: FeatBuildArgs, What: "build " + name + " with its build.args and build.target"}
}

// DroppedNote is the warning for settings GateSpec dropped.
func DroppedNote(svc, node string, v Version, d Dropped) string {
	f, _ := LookupFeature(d.Feature)
	return fmt.Sprintf("%s runs on %s without its %s: %s runs %s, and that needs displacer %s or newer (feature %s)",
		svc, node, d.Setting, node, v.Describe(), f.Since, d.Feature)
}
