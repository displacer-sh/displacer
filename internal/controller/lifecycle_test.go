package controller

import (
	"context"
	"testing"
)

func TestPhaseBusy_Phases_MarkServicesInTransition(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, phase, state, busy, want string
	}{
		{"up", "", "running", "", ""},
		{"up, missing", "", "missing", "", ""},
		{"starting, not there yet", StateStarting, "missing", "", StateStarting},
		{"starting, already running", StateStarting, "running", "", ""},
		{"stopping, running", StateStopping, "running", "", StateStopping},
		{"stopping, gone", StateStopping, "missing", "", StateStopping},
		{"a move says so itself", StateStarting, "exited", "moving to devbox", "moving to devbox"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := phaseBusy(tt.phase, ServiceStatus{State: tt.state, Busy: tt.busy})
			if got != tt.want {
				t.Errorf("phaseBusy = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDown_Status_ReadsStoppingNotMissing(t *testing.T) {
	t.Parallel()
	c, _, _ := moveSetup(t)
	var events []Event
	c.onEvent = func(e Event) { events = append(events, e) }
	ctx := context.Background()
	if st := c.Status(ctx); st.State != StateUp {
		t.Fatalf("before: state %q, want up", st.State)
	}

	c.Down(ctx)

	st := c.Status(ctx)
	if st.State != StateStopping {
		t.Errorf("state %q, want stopping", st.State)
	}
	for _, s := range st.Services {
		if s.Busy != StateStopping {
			t.Errorf("%s: busy %q (state %s), want stopping", s.Service, s.Busy, s.State)
		}
	}
	if len(events) == 0 || events[0].State != StateStopping {
		t.Errorf("events %+v, want a stopping lifecycle event first", events)
	}
}
