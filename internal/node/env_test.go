package node

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

func TestFillEnv_Secrets_FillOnlyUnsetOrEmpty(t *testing.T) {
	secrets := map[string]string{"API_KEY": "s3cret", "MODE": "secret-mode", "DB_PASS": "pw"}
	tests := []struct {
		name string
		env  []string
		want []string
	}{
		{"empty is filled, set wins, unset added", []string{"API_KEY=", "MODE=dev", "TZ=UTC"},
			[]string{"API_KEY=s3cret", "MODE=dev", "TZ=UTC", "DB_PASS=pw"}},
		{"bare name is empty", []string{"API_KEY"}, []string{"API_KEY=s3cret", "DB_PASS=pw", "MODE=secret-mode"}},
		{"nothing given", nil, []string{"API_KEY=s3cret", "DB_PASS=pw", "MODE=secret-mode"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := slices.Clone(tt.env)
			if got := fillEnv(tt.env, secrets); !slices.Equal(got, tt.want) {
				t.Errorf("fillEnv = %v, want %v", got, tt.want)
			}
			if !slices.Equal(in, tt.env) {
				t.Errorf("the spec's env changed: %v", tt.env)
			}
		})
	}
}

type secretCall struct{ owner, env string }

func TestRunService_Environment_SecretsOnlyInTheContainersEnv(t *testing.T) {
	var calls []secretCall
	opened := func(_ context.Context, owner, env string) (map[string]string, error) {
		calls = append(calls, secretCall{owner, env})
		return map[string]string{"API_KEY": "s3cret", "MODE": "secret-mode"}, nil
	}
	tests := []struct {
		name      string
		secrets   func(context.Context, string, string) (map[string]string, error)
		env       string
		wantErr   string
		wantEnv   []string
		wantCalls []secretCall
	}{
		{"opened and filled", opened, "dev", "", []string{"API_KEY=s3cret", "MODE=dev", "MODE2=x"}, []secretCall{{alice, "dev"}}},
		{"no environment, not opened", opened, "", "", []string{"API_KEY=", "MODE=dev", "MODE2=x"}, nil},
		{"can't open", nil, "dev", "can't open environments", nil, nil},
		{"opening fails", func(context.Context, string, string) (map[string]string, error) {
			return nil, errors.New("no key for dev")
		}, "dev", "environment dev: no key for dev", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls = nil
			f, d := newFakeDocker(t)
			r := New(d, "box", nil, Options{Owned: true, ReadyTimeout: 5 * time.Second, Secrets: tt.secrets,
				OwnerOf: func(*tunnel.Peer) string { return alice }})
			dev, _ := link(t, r)
			spec := wire.ServiceSpec{Project: "demo", Service: "api", Image: "x", Environment: tt.env,
				Env: []string{"API_KEY=", "MODE=dev", "MODE2=x"}}
			err := dev.Call(context.Background(), wire.MRunService, spec, nil)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || len(f.created) != 0 {
					t.Fatalf("err %v, created %d; want %q and nothing", err, len(f.created), tt.wantErr)
				}
				return
			}
			if err != nil || len(f.created) != 1 {
				t.Fatalf("err %v, created %d", err, len(f.created))
			}
			c := f.created[0]
			if !slices.Equal(c.Env, tt.wantEnv) || !slices.Equal(calls, tt.wantCalls) {
				t.Errorf("env %v, opened %v; want %v, %v", c.Env, calls, tt.wantEnv, tt.wantCalls)
			}
			if c.Labels[LabelEnv] != tt.env {
				t.Errorf("env label %q", c.Labels[LabelEnv])
			}
			for k, v := range c.Labels {
				if strings.Contains(v, "s3cret") || strings.Contains(v, "secret-mode") {
					t.Errorf("label %s holds a secret", k)
				}
			}
		})
	}
}
