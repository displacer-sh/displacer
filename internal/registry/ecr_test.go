package registry

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const ecrReg = "123456789012.dkr.ecr.eu-west-2.amazonaws.com"

func TestECRRegion_Hosts_RegionOrNot(t *testing.T) {
	t.Parallel()
	tests := []struct {
		prefix, want string
		ok           bool
	}{
		{ecrReg, "eu-west-2", true},
		{ecrReg + "/team/api", "eu-west-2", true},
		{"123456789012.dkr.ecr-fips.us-gov-west-1.amazonaws.com", "us-gov-west-1", true},
		{"123456789012.dkr.ecr.cn-north-1.amazonaws.com.cn", "cn-north-1", true},
		{"ghcr.io/acme", "", false},
		{"12345.dkr.ecr.us-east-1.amazonaws.com", "", false},
		{"public.ecr.aws/acme", "", false},
	}
	for _, tt := range tests {
		got, ok := ECRRegion(tt.prefix)
		if got != tt.want || ok != tt.ok {
			t.Errorf("ECRRegion(%q) = %q, %v; want %q, %v", tt.prefix, got, ok, tt.want, tt.ok)
		}
	}
}

func TestFromEnv_AuthAWS_ECRLoginWithNoSecret(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		values  map[string]string
		wantErr string // "": an ECR login
	}{
		{"ecr", map[string]string{"REGISTRY": ecrReg, "AUTH": "aws"}, ""},
		{"not ecr", map[string]string{"REGISTRY": "ghcr.io/acme", "AUTH": "aws"}, "isn't an ECR registry"},
		{"neither kind", map[string]string{"REGISTRY": ecrReg}, "or for ECR AUTH=aws"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, err := FromEnv("registry.ecr", tt.values)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if l.ECRRegion != "eu-west-2" || !l.Login.Anonymous() {
				t.Fatalf("login = %+v", l)
			}
		})
	}
}

// fakeAWS answers ECR password requests, counting them.
type fakeAWS struct {
	calls int
	err   error
	now   time.Time
}

func (f *fakeAWS) fetch(_ context.Context, region string) (string, string, time.Time, error) {
	f.calls++
	if f.err != nil {
		return "", "", time.Time{}, f.err
	}
	return "AWS", "pw-" + region + "-" + f.now.Format("15:04"), f.now.Add(12 * time.Hour), nil
}

func TestECRLogin_Passwords_KeptUntilAnHourBeforeTheyEnd(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	aws := &fakeAWS{now: start}
	e := NewECR()
	e.fetch = aws.fetch
	e.now = func() time.Time { return aws.now }
	tl, err := FromEnv("registry.ecr", map[string]string{"REGISTRY": ecrReg, "AUTH": "aws"})
	if err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		at        time.Duration // after start
		fail      bool
		wantCalls int
		wantPW    string // "": an error
	}{
		{0, false, 1, "pw-eu-west-2-09:00"},
		{10 * time.Hour, false, 1, "pw-eu-west-2-09:00"},           // still good
		{11*time.Hour + time.Minute, true, 2, ""},                  // within the hour: asks, AWS fails
		{11*time.Hour + 30*time.Second + time.Minute, true, 2, ""}, // the failure stands a minute
		{11*time.Hour + 3*time.Minute, false, 3, "pw-eu-west-2-20:03"},
	}
	for _, s := range steps {
		aws.now = start.Add(s.at)
		aws.err = nil
		if s.fail {
			aws.err = errors.New("no route to ecr")
		}
		got, err := e.Login(t.Context(), tl)
		if aws.calls != s.wantCalls {
			t.Fatalf("at %s: %d calls to AWS, want %d", s.at, aws.calls, s.wantCalls)
		}
		if s.wantPW == "" {
			if err == nil {
				t.Fatalf("at %s: no error", s.at)
			}
			continue
		}
		if err != nil || got.Login.Auth.Username != "AWS" || got.Login.Auth.Password != s.wantPW {
			t.Fatalf("at %s: login %+v, err %v; want password %s", s.at, got.Login.Auth, err, s.wantPW)
		}
	}
}

func TestECRLogin_OtherLogins_Untouched(t *testing.T) {
	t.Parallel()
	e := NewECR()
	e.fetch = func(context.Context, string) (string, string, time.Time, error) {
		t.Fatal("asked AWS for a login that isn't ECR's")
		return "", "", time.Time{}, nil
	}
	tl, err := FromEnv("registry.acme", map[string]string{"REGISTRY": "ghcr.io/acme", "USERNAME": "bot", "PASSWORD": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.Login(t.Context(), tl)
	if err != nil || got.Login.Auth.Password != "pw" {
		t.Fatalf("login %+v, err %v", got.Login.Auth, err)
	}
}
