package machine

import (
	"encoding/json"
	"maps"
	"os"
	"testing"
	"time"

	"displacer.sh/displacer/internal/sealed"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// sealEnv seals values for env to the given keys and signs env.set for it.
func (f *team) sealEnv(env string, version uint64, values map[string]string, to ...trust.PublicKey) (sealed.Envelope, trust.Record) {
	f.t.Helper()
	var rs []sealed.Recipient
	for _, k := range to {
		rs = append(rs, sealed.Recipient{ID: k.ID(), Box: k.Box})
	}
	e, err := sealed.Seal(env, version, values, rs)
	if err != nil {
		f.t.Fatal(err)
	}
	r := f.add(f.admin, trust.KindEnvSet, trust.EnvSetBody{Name: env, MachineTags: []string{}, Recipients: e.Recipients,
		Version: version, SHA256: e.Hash()})
	return e, r
}

// wireEnvelope is e as ctl.env.push params.
func wireEnvelope(t *testing.T, e sealed.Envelope) wire.CtlEnvelope {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return wire.CtlEnvelope{Env: e.Env, Version: e.Version, Envelope: b}
}

func TestEnvPush_Envelopes_KeptOnlyIfCurrent(t *testing.T) {
	t.Parallel()
	values := map[string]string{"API_KEY": "sk-test-1"}
	tests := []struct {
		name string
		make func(f *team, s *server) sealed.Envelope
		keep bool
	}{
		{"current, sealed to this machine", func(f *team, s *server) sealed.Envelope {
			e, _ := f.sealEnv("dev", 1, values, s.m.Key(), f.admin.Public())
			return e
		}, true},
		{"an older version", func(f *team, s *server) sealed.Envelope {
			old, _ := f.sealEnv("dev", 1, values, s.m.Key())
			f.sealEnv("dev", 2, values, s.m.Key())
			return old
		}, false},
		{"tampered", func(f *team, s *server) sealed.Envelope {
			e, _ := f.sealEnv("dev", 1, values, s.m.Key())
			e.Data = append([]byte(nil), e.Data...)
			e.Data[len(e.Data)-1] ^= 1
			return e
		}, false},
		{"not sealed to this machine", func(f *team, _ *server) sealed.Envelope {
			e, _ := f.sealEnv("dev", 1, values, f.admin.Public())
			return e
		}, false},
		{"no env.set", func(f *team, s *server) sealed.Envelope {
			e, _ := sealed.Seal("dev", 1, values, []sealed.Recipient{{ID: s.m.Key().ID(), Box: s.m.Key().Box}})
			return e
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newTeam(t)
			s := enrolledAs(t, f, "devbox")
			e := tt.make(f, s)
			if _, err := s.m.Log().Add(f.recs); err != nil {
				t.Fatal(err)
			}
			p := f.session(t, s, f.ownerDev, credOf(t, f.cert(f.ownerDev, time.Hour)))
			err := p.Call(t.Context(), wire.MCtlEnvPush, wireEnvelope(t, e), nil)
			if (err == nil) != tt.keep {
				t.Fatalf("push: %v, want kept %v", err, tt.keep)
			}
			got, err := s.m.Secrets(t.Context(), f.member[:12], "dev")
			if !tt.keep {
				if err == nil {
					t.Error("opened an envelope that was refused")
				}
				return
			}
			if err != nil || !maps.Equal(got, values) {
				t.Fatalf("secrets: %v", err)
			}
			if info, err := os.Stat(s.m.envelopePath("dev")); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("stored envelope: %v, %v", info, err)
			}
		})
	}
}

// TestSecrets_TeamBaseAndStale_Refused checks that a team base can't open
// environments yet, and that a stored envelope whose env.set changed is
// no longer opened and is dropped.
func TestSecrets_TeamBaseAndStale_Refused(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s := enrolledAs(t, f, "devbox")
	e, _ := f.sealEnv("dev", 1, map[string]string{"A": "1"}, s.m.Key())
	if _, err := s.m.Log().Add(f.recs); err != nil {
		t.Fatal(err)
	}
	if err := s.m.takeEnvelope(wireEnvelope(t, e)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.m.Secrets(t.Context(), "", "dev"); err == nil {
		t.Error("a team base opened an environment")
	}
	f.sealEnv("dev", 2, map[string]string{"A": "2"}, s.m.Key())
	if _, err := s.m.Log().Add(f.recs); err != nil {
		t.Fatal(err)
	}
	if _, err := s.m.Secrets(t.Context(), f.member[:12], "dev"); err == nil {
		t.Error("opened an envelope its env.set no longer names")
	}
	s.m.dropStale()
	if _, err := os.Stat(s.m.envelopePath("dev")); !os.IsNotExist(err) {
		t.Errorf("stale envelope kept: %v", err)
	}
}
