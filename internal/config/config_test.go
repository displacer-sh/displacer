package config

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoad_Empty_Defaults(t *testing.T) {
	c, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Dir != DefaultDir() || c.Agent.Listen != ":7443" || c.Agent.StateDir != filepath.Join(c.Dir, "agent") ||
		c.Daemon.DiscoverEvery != 3*time.Second || c.Runtime.ReadyTimeout != 3*time.Minute ||
		c.Log.Level != slog.LevelInfo || c.SocketPath() != filepath.Join(c.Dir, "ctl.sock") ||
		c.Agent.ImageCacheSize != 20<<30 || c.Agent.ImageCacheAge != 14*24*time.Hour ||
		c.Agent.IdleSleep != 2*time.Hour || c.Agent.OwnerMemory != 0 || c.Agent.ServiceMemory != 1<<30 || c.Agent.ServiceCPUs != 1 ||
		c.Events.MaxAge != 30*24*time.Hour || c.Events.MaxSize != 64<<20 || c.Events.Stdout {
		t.Errorf("defaults = %+v", c)
	}
}

func TestLoad_Set_Overrides(t *testing.T) {
	c, err := Load(map[string]string{
		"DISPLACER_CONFIG_DIR":       "/srv/sw",
		"DISPLACER_LOG_LEVEL":        "debug",
		"DISPLACER_NODE":             "laptop",
		"DISPLACER_DISCOVER_EVERY":   "500ms",
		"DOCKER_HOST":                "unix:///tmp/d.sock",
		"DISPLACER_IMAGE_CACHE_SIZE": "512MB",
		"DISPLACER_IDLE_SLEEP":       "0",
		"DISPLACER_OWNER_MEMORY":     "8GB",
		"DISPLACER_OWNER_CPUS":       "2.5",
		"DISPLACER_OWNER_CONTAINERS": "12",
		"DISPLACER_EVENTS_MAX_SIZE":  "0",
		"DISPLACER_EVENTS_STDOUT":    "true",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Agent.IdleSleep != 0 || c.Agent.OwnerMemory != 8<<30 || c.Agent.OwnerCPUs != 2.5 || c.Agent.OwnerContainers != 12 {
		t.Errorf("agent = %+v", c.Agent)
	}
	if c.Events.MaxSize != 0 || !c.Events.Stdout || c.EventsDir() != "/srv/sw/events" {
		t.Errorf("events = %+v in %s", c.Events, c.EventsDir())
	}
	if c.Agent.StateDir != "/srv/sw/agent" || c.Log.Level != slog.LevelDebug || c.Daemon.Node != "laptop" ||
		c.Daemon.DiscoverEvery != 500*time.Millisecond || c.Docker.Host != "unix:///tmp/d.sock" ||
		c.Agent.ImageCacheSize != 512<<20 {
		t.Errorf("got %+v", c)
	}
}

func TestLoad_Invalid_ReportsEveryVariable(t *testing.T) {
	_, err := Load(map[string]string{
		"DISPLACER_CONFIG_DIR":       "relative/dir",
		"DISPLACER_LOG_LEVEL":        "loud",
		"DISPLACER_LOG_FORMAT":       "xml",
		"DISPLACER_READY_TIMEOUT":    "soon",
		"DISPLACER_CONNECT_TIMEOUT":  "-1s",
		"DISPLACER_NODE":             "My Laptop",
		"DOCKER_HOST":                "ssh://box",
		"DISPLACER_IMAGE_CACHE_SIZE": "lots",
		"DISPLACER_IMAGE_CACHE_AGE":  "-1h",
		"DISPLACER_IDLE_SLEEP":       "10ms",
		"DISPLACER_OWNER_CONTAINERS": "-1",
		"DISPLACER_OWNER_CPUS":       "1",
		"DISPLACER_SERVICE_CPUS":     "2",
		"DISPLACER_SERVICE_MEMORY":   "0",
		"DISPLACER_EVENTS_MAX_AGE":   "-1h",
		"DISPLACER_EVENTS_MAX_SIZE":  "-5MB",
	})
	want := []string{"DISPLACER_CONFIG_DIR", "DISPLACER_LOG_LEVEL", "DISPLACER_LOG_FORMAT", "DISPLACER_READY_TIMEOUT",
		"DISPLACER_CONNECT_TIMEOUT", "DISPLACER_NODE", "DOCKER_HOST", "DISPLACER_IMAGE_CACHE_SIZE", "DISPLACER_IMAGE_CACHE_AGE",
		"DISPLACER_IDLE_SLEEP", "DISPLACER_OWNER_CONTAINERS", "DISPLACER_SERVICE_CPUS", "DISPLACER_SERVICE_MEMORY",
		"DISPLACER_EVENTS_MAX_AGE", "DISPLACER_EVENTS_MAX_SIZE"}
	for _, v := range want {
		found := false
		for _, e := range unwrap(err) {
			var ve ValidationError
			found = found || errors.As(e, &ve) && ve.Var == v
		}
		if !found {
			t.Errorf("no error for %s in %v", v, err)
		}
	}
}

func unwrap(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return j.Unwrap()
	}
	return []error{err}
}

func TestEnviron_ProcessWinsOverFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.env")
	if err := os.WriteFile(p, []byte("DISPLACER_NODE=fromfile\nexport DISPLACER_LOG_FORMAT=json # comment\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DISPLACER_NODE", "fromenv")
	vars, err := Environ(p)
	if err != nil {
		t.Fatal(err)
	}
	if vars["DISPLACER_NODE"] != "fromenv" || vars["DISPLACER_LOG_FORMAT"] != "json" {
		t.Errorf("node=%q format=%q", vars["DISPLACER_NODE"], vars["DISPLACER_LOG_FORMAT"])
	}
}

func TestEnviron_MissingFile_ErrorOnlyWhenNamed(t *testing.T) {
	t.Setenv("DISPLACER_CONFIG_DIR", t.TempDir())
	t.Setenv("DISPLACER_ENV_FILE", "")
	if _, err := Environ(""); err != nil {
		t.Errorf("default file missing: %v", err)
	}
	if _, err := Environ(filepath.Join(t.TempDir(), "nope.env")); err == nil {
		t.Error("named file missing: want an error")
	}
}

func TestLoad_RouterListen_LoopbackOnly(t *testing.T) {
	tests := []struct {
		value, addr string
		ok          bool
	}{
		{"", "127.0.0.1:7480", true}, // unset: the default
		{"none", "", true},
		{":7481", "127.0.0.1:7481", true},
		{"localhost:80", "localhost:80", true},
		{"[::1]:7480", "[::1]:7480", true},
		{"0.0.0.0:7480", "", false},
		{"192.168.1.2:7480", "", false},
		{"7480", "", false},
		{":99999", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			env := map[string]string{}
			if tt.value != "" {
				env["DISPLACER_ROUTER_LISTEN"] = tt.value
			}
			c, err := Load(env)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v, want ok=%v", err, tt.ok)
			}
			if tt.ok && c.RouterAddr() != tt.addr {
				t.Errorf("RouterAddr = %q, want %q", c.RouterAddr(), tt.addr)
			}
		})
	}
}

func TestLoad_Control_DefaultsAndChecks(t *testing.T) {
	c, err := Load(map[string]string{"DISPLACER_CONFIG_DIR": "/srv/r", "DISPLACER_CONTROL_LISTEN": "none"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Control.Listen != "" || c.Control.Name != "control" || c.Control.StateDir != "/srv/r/control" ||
		c.Control.CertTTL != 15*time.Minute {
		t.Errorf("control = %+v", c.Control)
	}
	_, err = Load(map[string]string{"DISPLACER_CONTROL_CERT_TTL": "48h", "DISPLACER_CONTROL_LISTEN": "7444", "DISPLACER_CONTROL_NAME": "Ctl"})
	var errs []error
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		errs = j.Unwrap()
	}
	reported := map[string]bool{}
	for _, e := range errs {
		var ve ValidationError
		if errors.As(e, &ve) {
			reported[ve.Var] = true
		}
	}
	for _, v := range []string{"DISPLACER_CONTROL_CERT_TTL", "DISPLACER_CONTROL_LISTEN", "DISPLACER_CONTROL_NAME"} {
		if !reported[v] {
			t.Errorf("%s not reported in %v", v, err)
		}
	}
}

func TestLoad_StripePublishableKey_Checked(t *testing.T) {
	stripe := map[string]string{"DISPLACER_STRIPE_SECRET": "sk_test_1", "DISPLACER_STRIPE_WEBHOOK_SECRET": "whsec_1",
		"DISPLACER_STRIPE_PRICE_TEAM": "price_1"}
	with := func(k, v string) map[string]string {
		m := map[string]string{k: v}
		for a, b := range stripe {
			m[a] = b
		}
		return m
	}
	tests := []struct {
		name    string
		env     map[string]string
		wantBad bool
	}{
		{"set", with("DISPLACER_STRIPE_PUBLISHABLE_KEY", "pk_test_1"), false},
		{"missing", stripe, true},
		{"a secret key", with("DISPLACER_STRIPE_PUBLISHABLE_KEY", "sk_test_1"), true},
		{"stripe-mock needs none", with("DISPLACER_STRIPE_API", "http://127.0.0.1:12111"), false},
		{"no stripe needs none", map[string]string{}, false},
	}
	for _, tt := range tests {
		c, err := Load(tt.env)
		var ve ValidationError
		bad := errors.As(err, &ve) && ve.Var == "DISPLACER_STRIPE_PUBLISHABLE_KEY"
		if bad != tt.wantBad || (!tt.wantBad && err != nil) {
			t.Errorf("%s: %v", tt.name, err)
		}
		if tt.name == "set" && c.Billing.StripePublishableKey != "pk_test_1" {
			t.Errorf("key = %q", c.Billing.StripePublishableKey)
		}
	}
}
