package controller

import (
	"regexp"
	"strings"
)

// Upgrade is an event as it would be written now. Logs written before
// events said what they are about have only the words (and, for a while,
// "change"); Upgrade reads what it can from those, so their history shows
// as structured as the new. An event that already has a kind is returned
// as it is. The words matched are the controller's and the daemon's own,
// as they were when those logs were written.
func Upgrade(e Event) Event {
	if e.Kind != "" {
		return e
	}
	if ch := e.Change; ch != nil {
		e = e.With(*ch)
		e.Change = nil
		if e.Outcome == OutcomeFailed && e.Error == "" {
			e.Error = failureWords(e.Message, e.Service)
		}
		return e
	}
	if e.Call != nil {
		e.Kind, e.Agent = KindCall, e.Call.Agent
		return e
	}
	if e.State != "" {
		e.Kind = KindState
		if e.State == StateFailed {
			e.Outcome = OutcomeFailed
		}
		return e
	}
	for _, r := range legacyRules {
		if m := r.re.FindStringSubmatch(e.Message); m != nil {
			r.read(&e, m)
			if e.Kind == "" {
				e.Kind = KindNote
			}
			return e
		}
	}
	e.Kind = legacyKind(e.Message)
	if legacyProblem(e.Message) {
		e.Outcome = OutcomeFailed
	}
	return e
}

// failureWords is a failed change's error: its words after the service's
// name and the verb.
func failureWords(msg, svc string) string {
	msg = strings.TrimPrefix(msg, svc+": ")
	for _, p := range []string{"failed before stopping it: ", "fork failed: ", "failed: "} {
		msg = strings.TrimPrefix(msg, p)
	}
	return msg
}

type legacyRule struct {
	re   *regexp.Regexp
	read func(e *Event, m []string)
}

func on(kind, outcome string) func(e *Event, m []string) {
	return func(e *Event, m []string) {
		e.Kind, e.Service, e.Outcome = kind, m[1], outcome
		if len(m) > 2 {
			e.To = m[2]
		}
	}
}

// legacyRules are tried in order; the first that matches reads the event.
var legacyRules = []legacyRule{
	{regexp.MustCompile(`^coding agent (.+) (connected|disconnected)$`), func(e *Event, m []string) {
		e.Kind, e.Agent, e.Outcome = KindCoding, m[1], OutcomeStarted
		if m[2] == "disconnected" {
			e.Outcome = OutcomeDone
		}
	}},
	{regexp.MustCompile(`^(\S+): move failed \(([^)]*)\): (.*?)(?:; going back to \S+)?$`), func(e *Event, m []string) {
		e.Kind, e.Service, e.Step, e.Error, e.Outcome = KindMove, m[1], m[2], m[3], OutcomeFailed
	}},
	{regexp.MustCompile(`^(\S+): fork failed: (.*)`), func(e *Event, m []string) {
		e.Kind, e.Service, e.Error, e.Outcome = KindFork, m[1], m[2], OutcomeFailed
	}},
	{regexp.MustCompile(`^(\S+): not moving to (\S+): (.*)`), func(e *Event, m []string) {
		e.Kind, e.Service, e.To, e.Error, e.Outcome = KindMove, m[1], m[2], m[3], OutcomeFailed
	}},
	{regexp.MustCompile(`^(\S+): failed(?: before stopping it)?: (.*)`), func(e *Event, m []string) {
		e.Service, e.Error, e.Outcome = m[1], m[2], OutcomeFailed
	}},
	{regexp.MustCompile(`^(\S+): moving to (\S+)`), on(KindMove, OutcomeStarted)},
	{regexp.MustCompile(`^(\S+): redeploying on (\S+)`), on(KindRebuild, OutcomeStarted)},
	{regexp.MustCompile(`^(\S+): now on (\S+?)(?: \(|$)`), on(KindMove, OutcomeDone)},
	{regexp.MustCompile(`^(\S+): moved with `), on(KindMove, OutcomeDone)},
	{regexp.MustCompile(`^(\S+): forking onto (\S+)`), on(KindFork, OutcomeStarted)},
	{regexp.MustCompile(`^(\S+): forked on (\S+?)(?: \(|$)`), on(KindFork, OutcomeDone)},
	{regexp.MustCompile(`^(\S+): unforked`), on(KindUnfork, OutcomeDone)},
	{regexp.MustCompile(`^(\S+): leaving team \S+ server for your own on (\S+?),`), on(KindFork, OutcomeDone)},
	{regexp.MustCompile(`^(\S+): going back to the team's server on (\S+?) `), on(KindUnfork, OutcomeDone)},
	{regexp.MustCompile(`^(\S+): needed for (\S+)`), func(e *Event, m []string) {
		e.Kind, e.Service, e.Step = KindNeed, m[1], m[2]
	}},
	{regexp.MustCompile(`^(\S+) is running on (\S+)$`), on(KindRunning, "")},
	{regexp.MustCompile(`^building (\S+) on (\S+)$`), on(KindBuild, OutcomeStarted)},
	{regexp.MustCompile(`^sync: done`), func(e *Event, _ []string) { e.Kind, e.Outcome = KindSync, OutcomeDone }},
	{regexp.MustCompile(`^sync failed: (.*)`), func(e *Event, m []string) {
		e.Kind, e.Outcome, e.Error = KindSync, OutcomeFailed, m[1]
	}},
	{regexp.MustCompile(`^sync: forking`), func(e *Event, _ []string) { e.Kind, e.Outcome = KindSync, OutcomeStarted }},
}

// legacyKind is a kind from an event's words, for the rest.
func legacyKind(msg string) string {
	m := strings.ToLower(msg)
	for _, r := range []struct {
		kind  string
		words []string
	}{
		{KindDatabase, []string{"database"}},
		{KindLink, []string{"linked", "link to", "introduce", "relay", "p2p"}},
	} {
		for _, w := range r.words {
			if strings.Contains(m, w) {
				return r.kind
			}
		}
	}
	return KindNote
}

// legacyProblem is whether an event's words report a problem.
func legacyProblem(msg string) bool {
	m := strings.ToLower(msg)
	for _, w := range []string{"failed", "can't", "cannot", "could not", "unavailable", "error", "stopped:", "refused", "timed out"} {
		if strings.Contains(m, w) {
			return true
		}
	}
	return false
}
