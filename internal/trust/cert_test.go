package trust

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestVerifyCert_Valid_ReturnsSubject(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	head, _ := f.s.Head()
	now := f.now

	c, err := IssueCert(f.ctl, "team-1", f.memDevID, false, fp("mem-dev"), head, now.Add(15*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	sub, err := f.s.VerifyCert(c, fp("mem-dev"), now)
	if err != nil {
		t.Fatal(err)
	}
	want := Subject{Person: f.member, Identity: "github:mel", Role: RoleMember, Device: f.memDevID}
	if sub.Person != want.Person || sub.Identity != want.Identity || sub.Role != want.Role || sub.Device != want.Device || sub.Machine {
		t.Fatalf("subject = %+v, want %+v", sub, want)
	}

	mc, err := IssueCert(f.ctl, "team-1", "devbox", true, fp("devbox"), head, now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	sub, err = f.s.VerifyCert(mc, fp("devbox"), now)
	if err != nil {
		t.Fatal(err)
	}
	if !sub.Machine || sub.Name != "devbox" || !slices.Equal(sub.Tags, []string{"env:dev"}) {
		t.Fatalf("machine subject = %+v", sub)
	}
}

func TestVerifyCert_BadCerts_Refused(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(f *fixture)
		cert  func(f *fixture, head uint64) Cert
		tls   string
		want  error
	}{
		{"expired", nil, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), head, f.now.Add(-time.Second))
		}, fp("mem-dev"), ErrCert},
		{"too long", nil, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), head, f.now.Add(MaxCertLife+time.Minute))
		}, fp("mem-dev"), ErrCert},
		{"wrong TLS", nil, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), head, f.now.Add(time.Minute))
		}, fp("someone-else"), ErrCert},
		{"cert for another device's TLS", nil, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, f.memDevID, false, fp("owner-dev"), head, f.now.Add(time.Minute))
		}, fp("owner-dev"), ErrCert},
		{"unknown signer", nil, func(f *fixture, head uint64) Cert {
			return issue(f, mustKey(f.t), f.memDevID, false, fp("mem-dev"), head, f.now.Add(time.Minute))
		}, fp("mem-dev"), ErrCert},
		{"admin key is not a control key", nil, func(f *fixture, head uint64) Cert {
			return issue(f, f.admin, f.memDevID, false, fp("mem-dev"), head, f.now.Add(time.Minute))
		}, fp("mem-dev"), ErrCert},
		{"removed control key", func(f *fixture) {
			f.apply(f.admin, KindControlRemove, ControlRemoveBody{Key: f.ctl.ID()})
		}, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), head, f.now.Add(time.Minute))
		}, fp("mem-dev"), ErrCert},
		{"bad signature", nil, func(f *fixture, head uint64) Cert {
			c := issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), head, f.now.Add(time.Minute))
			c.Subject = f.ownerDevID
			return c
		}, fp("mem-dev"), ErrCert},
		{"revoked device", func(f *fixture) {
			f.apply(f.admin, KindDeviceRevoke, DeviceRevokeBody{ID: f.memDevID})
		}, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), head, f.now.Add(time.Minute))
		}, fp("mem-dev"), ErrCert},
		{"removed person", func(f *fixture) {
			f.apply(f.admin, KindPersonRemove, PersonRemoveBody{ID: f.member})
		}, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), head, f.now.Add(time.Minute))
		}, fp("mem-dev"), ErrCert},
		{"removed machine", func(f *fixture) {
			f.apply(f.admin, KindMachineRemove, MachineRemoveBody{Name: "devbox"})
		}, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, "devbox", true, fp("devbox"), head, f.now.Add(time.Minute))
		}, fp("devbox"), ErrCert},
		{"device cert claiming to be a machine", nil, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, f.memDevID, true, fp("mem-dev"), head, f.now.Add(time.Minute))
		}, fp("mem-dev"), ErrCert},
		{"another team", nil, func(f *fixture, head uint64) Cert {
			c, _ := IssueCert(f.ctl, "team-2", f.memDevID, false, fp("mem-dev"), head, f.now.Add(time.Minute))
			return c
		}, fp("mem-dev"), ErrCert},
		{"ahead with a bad signature", nil, func(f *fixture, head uint64) Cert {
			c := issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), head+1, f.now.Add(time.Minute))
			c.Subject = f.ownerDevID
			return c
		}, fp("mem-dev"), ErrCert},
		{"ahead and expired", nil, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), head+1, f.now.Add(-time.Second))
		}, fp("mem-dev"), ErrCert},
		{"ahead for another TLS identity", nil, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), head+1, f.now.Add(time.Minute))
		}, fp("someone-else"), ErrCert},
		{"ahead from a signer not known yet", nil, func(f *fixture, head uint64) Cert {
			return issue(f, mustKey(f.t), f.memDevID, false, fp("mem-dev"), head+1, f.now.Add(time.Minute))
		}, fp("mem-dev"), ErrBehind},
		{"behind", nil, func(f *fixture, head uint64) Cert {
			return issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), head+1, f.now.Add(time.Minute))
		}, fp("mem-dev"), ErrBehind},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			if c.setup != nil {
				c.setup(f)
			}
			head, _ := f.s.Head()
			_, err := f.s.VerifyCert(c.cert(f, head), c.tls, f.now)
			if !errors.Is(err, c.want) {
				t.Fatalf("VerifyCert = %v, want %v", err, c.want)
			}
		})
	}
}

func TestVerifyCert_HeadZero_Accepted(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	c := issue(f, f.ctl, f.memDevID, false, fp("mem-dev"), 0, f.now.Add(time.Minute))
	if _, err := f.s.VerifyCert(c, fp("mem-dev"), f.now); err != nil {
		t.Fatalf("VerifyCert(head 0) = %v", err)
	}
}

func TestIssueCert_BadTLS_Refused(t *testing.T) {
	t.Parallel()
	if _, err := IssueCert(mustKey(t), "t", "s", false, "abc", 1, time.Now()); err == nil {
		t.Fatal("IssueCert took a malformed TLS fingerprint")
	}
}

func issue(f *fixture, k Key, subject string, machine bool, tls string, head uint64, notAfter time.Time) Cert {
	f.t.Helper()
	c, err := IssueCert(k, "team-1", subject, machine, tls, head, notAfter)
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}
