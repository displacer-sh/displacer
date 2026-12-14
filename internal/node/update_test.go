package node

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

func TestUpdate_Callers_AskedOrRefused(t *testing.T) {
	var asked wire.UpdateParams
	hook := func(_ context.Context, p wire.UpdateParams) (wire.UpdateResult, func(), error) {
		asked = p
		return wire.UpdateResult{Outcome: wire.UpdateCurrent, From: "0.2.0"}, nil, nil
	}
	params, _ := json.Marshal(wire.UpdateParams{Version: "0.3.0", Check: true})
	tests := []struct {
		name    string
		owned   bool
		person  string
		hook    func(context.Context, wire.UpdateParams) (wire.UpdateResult, func(), error)
		wantErr string // "": the hook answers
	}{
		{"a person on an agent", true, "aaaaaaaaaaaa", hook, ""},
		{"another machine on an agent", true, "", hook, "only a person's device"},
		{"no release channel", true, "aaaaaaaaaaaa", nil, "no release channel"},
		{"a laptop's own runtime", false, "", hook, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked = wire.UpdateParams{}
			r := New(nil, "n", nil, Options{Owned: tt.owned, Update: tt.hook})
			res, _, err := r.update(t.Context(), tt.person, params)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || res.Outcome != wire.UpdateCurrent || asked.Version != "0.3.0" || !asked.Check {
				t.Fatalf("update = %+v, %v; asked %+v", res, err, asked)
			}
		})
	}
}

func TestReleaseStatus_InStats_WhenSet(t *testing.T) {
	r := New(nil, "n", nil, Options{})
	if r.releaseStatus() != nil {
		t.Fatal("a status with no channel")
	}
	want := &wire.ReleaseStatus{Offered: "0.3.0", Newer: true}
	r = New(nil, "n", nil, Options{Release: func() *wire.ReleaseStatus { return want }})
	if got := r.releaseStatus(); got != want {
		t.Fatalf("releaseStatus = %+v", got)
	}
}
