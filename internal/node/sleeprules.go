package node

import (
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// sleeper is one service container as the sleep rules see it.
type sleeper struct {
	name, project, service string
	awake, idle, never     bool
	ports, job             bool // job: a job, or another that runs once (runsOnce)
	deps                   []string
}

// sleeperOf reads what the sleep rules need from a container's labels.
func sleeperOf(name string, labels map[string]string, awake bool) sleeper {
	return sleeper{name: name, project: labels[LabelProject], service: labels[LabelService], awake: awake,
		never: labels[LabelSleep] == "never", ports: labels[LabelPorts] != "", job: runsOnce(labels), deps: splitList(labels[LabelDepends])}
}

// decide picks the awake, idle containers to put to sleep, in the order
// to stop them: workers first, then services before what they depend on.
//
// It starts from every idle service with ports, then takes back any that
// an awake service with ports depends on, until nothing changes. A worker
// sleeps once every dependency it has here is asleep or about to be.
func decide(ss []sleeper) []sleeper {
	key := func(s sleeper) string { return s.project + "/" + s.service }
	by := map[string]sleeper{}
	for _, s := range ss {
		by[key(s)] = s
	}
	can := func(s sleeper) bool { return s.awake && s.idle && !s.never && !s.job }
	asleep := map[string]bool{}
	for _, s := range ss {
		if can(s) && s.ports {
			asleep[key(s)] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, s := range ss {
			if !s.awake || !s.ports || asleep[key(s)] {
				continue
			}
			for _, d := range s.deps {
				if k := s.project + "/" + d; asleep[k] {
					delete(asleep, k)
					changed = true
				}
			}
		}
	}
	var workers []sleeper
	for _, s := range ss {
		if !can(s) || s.ports || len(s.deps) == 0 {
			continue
		}
		all := true
		for _, d := range s.deps {
			dep, here := by[s.project+"/"+d]
			if !here || (dep.awake && !asleep[key(dep)]) {
				all = false
			}
		}
		if all {
			workers = append(workers, s)
		}
	}
	sortSleepers(workers)
	return append(workers, stopOrder(ss, asleep)...)
}

// stopOrder lists the sleepers in set so that each comes before what it
// depends on. Compose refuses dependency cycles, so on one it just takes
// what's left in name order.
func stopOrder(ss []sleeper, set map[string]bool) []sleeper {
	var out []sleeper
	left := map[string]sleeper{}
	for _, s := range ss {
		if set[s.project+"/"+s.service] {
			left[s.project+"/"+s.service] = s
		}
	}
	for len(left) > 0 {
		var round []sleeper
		for _, s := range left {
			needed := false
			for _, o := range left {
				if o.project == s.project && contains(o.deps, s.service) {
					needed = true
				}
			}
			if !needed {
				round = append(round, s)
			}
		}
		if len(round) == 0 {
			for _, s := range left {
				round = append(round, s)
			}
		}
		sortSleepers(round)
		for _, s := range round {
			delete(left, s.project+"/"+s.service)
		}
		out = append(out, round...)
	}
	return out
}

// sortSleepers sorts by container name, so the order is stable.
func sortSleepers(ss []sleeper) {
	sort.Slice(ss, func(i, j int) bool { return ss[i].name < ss[j].name })
}

// contains reports whether list holds s.
func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// splitList reads a comma-separated label value.
func splitList(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

// labelPorts reads a container's ports label (joinInts).
func labelPorts(labels map[string]string) []int {
	var out []int
	for _, p := range splitList(labels[LabelPorts]) {
		if n, err := strconv.Atoi(p); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// joinConditions writes depends_on conditions as a label value
// (LabelConditions), sorted by service.
func joinConditions(conds map[string]string) string {
	parts := make([]string, 0, len(conds))
	for _, d := range slices.Sorted(maps.Keys(conds)) {
		parts = append(parts, d+"="+conds[d])
	}
	return strings.Join(parts, ",")
}

// labelConditions reads a container's conditions label: nil without one.
func labelConditions(labels map[string]string) map[string]string {
	v, ok := labels[LabelConditions]
	if !ok {
		return nil
	}
	out := map[string]string{}
	for _, p := range splitList(v) {
		if d, c, ok := strings.Cut(p, "="); ok {
			out[d] = c
		}
	}
	return out
}

// joinInts writes ports as a comma-separated label value.
func joinInts(ns []int) string {
	parts := make([]string, len(ns))
	for i, n := range ns {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}
