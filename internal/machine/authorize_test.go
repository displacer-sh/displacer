package machine

import (
	"testing"

	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// opBy is an operation by d's person, asking for capability in env.
func opBy(d device, capability, env string) node.Op {
	return node.Op{Owner: d.person[:12], Device: d.tls.Fingerprint, Capability: capability,
		Action: wire.MRunService, Project: "app", Service: "api", Env: env}
}

func TestAuthorize_Policy_AllowsOnlyWhatItGrants(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s := enrolledAs(t, f, "devbox", "env:dev")
	gpu := enrolledAs(t, f, "big", "gpu")
	tests := []struct {
		name  string
		on    *server
		dev   device
		op    node.Op
		allow bool
	}{
		{"member runs in dev", s, f.memDev, opBy(f.memDev, policy.Run, "dev"), true},
		{"member runs with no environment", s, f.memDev, opBy(f.memDev, policy.Run, ""), false},
		{"member execs in dev", s, f.memDev, opBy(f.memDev, policy.Exec, "dev"), true},
		{"member runs in staging, no gpu tag", s, f.memDev, opBy(f.memDev, policy.Run, "staging"), false},
		{"member runs in staging on a gpu machine", gpu, f.memDev, opBy(f.memDev, policy.Run, "staging"), true},
		{"member execs in staging on a gpu machine", gpu, f.memDev, opBy(f.memDev, policy.Exec, "staging"), false},
		{"member deploys", s, f.memDev, opBy(f.memDev, policy.Deploy, "dev"), false},
		{"viewer runs", s, f.viewDev, opBy(f.viewDev, policy.Run, "dev"), false},
		{"viewer execs", s, f.viewDev, opBy(f.viewDev, policy.Exec, "dev"), false},
		{"owner deploys anywhere", s, f.ownerDev, opBy(f.ownerDev, policy.Deploy, "prod"), true},
		{"owner of the session isn't the device's person", s, f.memDev, opBy(f.ownerDev, policy.Run, "dev"), false},
		{"owner updates the machine", s, f.ownerDev, opBy(f.ownerDev, node.AdminOnly, ""), true},
		{"member updates the machine", gpu, f.memDev, opBy(f.memDev, node.AdminOnly, ""), false},
		{"viewer updates the machine", s, f.viewDev, opBy(f.viewDev, node.AdminOnly, ""), false},
		{"member runs what reaches the machine", s, f.memDev, opBy(f.memDev, policy.Host, "dev"), false},
		{"owner runs what reaches the machine", s, f.ownerDev, opBy(f.ownerDev, policy.Host, "dev"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := &tunnel.Peer{Name: "dev", Fingerprint: tt.dev.tls.Fingerprint}
			err := tt.on.m.Authorize(t.Context(), p, tt.op)
			if (err == nil) != tt.allow {
				t.Errorf("allowed %v (%v), want %v", err == nil, err, tt.allow)
			}
		})
	}
}

// TestAuthorize_Refusals_DenyAll checks that after a device is revoked, a
// person removed, a policy that doesn't parse is set, or this machine is
// removed, nothing is allowed, owners included.
func TestAuthorize_Refusals_DenyAll(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		dev    func(f *team) device
		change func(f *team) trust.Record
	}{
		{"device revoked", func(f *team) device { return f.memDev },
			func(f *team) trust.Record {
				return f.add(f.admin, trust.KindDeviceRevoke, trust.DeviceRevokeBody{ID: f.memDev.id})
			}},
		{"person removed", func(f *team) device { return f.memDev },
			func(f *team) trust.Record {
				return f.add(f.admin, trust.KindPersonRemove, trust.PersonRemoveBody{ID: f.member})
			}},
		{"policy doesn't parse", func(f *team) device { return f.ownerDev },
			func(f *team) trust.Record {
				return f.add(f.admin, trust.KindPolicy, trust.PolicyBody{Document: "grants: [{who: [nobody]}]\n"})
			}},
		{"machine removed", func(f *team) device { return f.ownerDev },
			func(f *team) trust.Record {
				return f.add(f.admin, trust.KindMachineRemove, trust.MachineRemoveBody{Name: "devbox"})
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newTeam(t)
			s, _ := enrolled(t, f)
			d := tt.dev(f)
			p := &tunnel.Peer{Name: "dev", Fingerprint: d.tls.Fingerprint}
			if err := s.m.Authorize(t.Context(), p, opBy(d, policy.Run, "dev")); err != nil {
				t.Fatalf("before: %v", err)
			}
			if _, err := s.m.Log().Add([]trust.Record{tt.change(f)}); err != nil {
				t.Fatal(err)
			}
			if err := s.m.Authorize(t.Context(), p, opBy(d, policy.Run, "dev")); err == nil {
				t.Error("allowed after the change")
			}
		})
	}
}

// TestAuthorize_NoPolicy_DenyAll checks that a team with no policy record
// allows nothing. newTeam's last record is its policy, so it's dropped.
func TestAuthorize_NoPolicy_DenyAll(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	f.recs = f.recs[:len(f.recs)-1]
	f.st = trust.NewState()
	for _, r := range f.recs {
		if err := f.st.Apply(r); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := enrolled(t, f)
	p := &tunnel.Peer{Name: "dev", Fingerprint: f.ownerDev.tls.Fingerprint}
	if err := s.m.Authorize(t.Context(), p, opBy(f.ownerDev, policy.Run, "dev")); err == nil {
		t.Error("allowed with no policy")
	}
}
