package machine

import (
	"strings"
	"testing"
)

func TestTeamLogins_RegistryEnvs_OpenedOthersIgnored(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s := enrolledAs(t, f, "devbox")
	reg, _ := f.sealEnv("registry.acme", 1, map[string]string{"REGISTRY": "ghcr.io/acme", "USERNAME": "bot", "PASSWORD": "pw"}, s.m.Key())
	dev, _ := f.sealEnv("dev", 1, map[string]string{"REGISTRY": "x", "USERNAME": "u", "PASSWORD": "p"}, s.m.Key())
	f.sealEnv("registry.other", 1, map[string]string{"REGISTRY": "quay.io", "USERNAME": "u", "PASSWORD": "p"}, f.admin.Public())
	if _, err := s.m.Log().Add(f.recs); err != nil {
		t.Fatal(err)
	}
	if err := s.m.takeEnvelope(wireEnvelope(t, reg)); err != nil {
		t.Fatal(err)
	}
	if err := s.m.takeEnvelope(wireEnvelope(t, dev)); err != nil {
		t.Fatal(err)
	}
	got, err := s.m.TeamLogins(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Env != "registry.acme" || got[0].Prefix != "ghcr.io/acme" || got[0].Login.Auth.Password != "pw" {
		t.Fatalf("logins = %+v", got)
	}
}

func TestTeamLogins_BadValues_ReportedWithoutValues(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s := enrolledAs(t, f, "devbox")
	e, _ := f.sealEnv("registry.broken", 1, map[string]string{"USERNAME": "bot", "PASSWORD": "hunter2"}, s.m.Key())
	if _, err := s.m.Log().Add(f.recs); err != nil {
		t.Fatal(err)
	}
	if err := s.m.takeEnvelope(wireEnvelope(t, e)); err != nil {
		t.Fatal(err)
	}
	got, err := s.m.TeamLogins(t.Context())
	if err == nil || len(got) != 0 {
		t.Fatalf("logins = %+v, err = %v", got, err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("error carries a value: %v", err)
	}
}
