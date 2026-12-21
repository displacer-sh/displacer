package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"k8s.io/apimachinery/pkg/api/resource"

	"displacer.sh/displacer/internal/provision"
	"displacer.sh/displacer/internal/release"
	"displacer.sh/displacer/internal/selfupdate"
)

// ValidationError is one variable with a value that can't be used.
type ValidationError struct {
	// Var is the variable's name, such as DISPLACER_LOG_LEVEL.
	Var string
	// Message says what is wrong with its value.
	Message string
}

// Error returns the variable and the message, as "VAR: message".
func (e ValidationError) Error() string { return e.Var + ": " + e.Message }

// Load reads the variables in environ (Environ in production, a literal map
// in tests) into a Config and validates it. Every problem is reported, not
// just the first, and each variable gets at most one complaint: a value that
// failed to parse isn't also reported by the checks that follow.
//
// Dir and Agent.Name start at their machine-dependent defaults and keep them
// unless environ sets them. The value "none" for a listen address means no
// listener and becomes "". Load returns the Config it built even when it
// returns an error.
func Load(environ map[string]string) (Config, error) {
	c := Config{Dir: DefaultDir(), Agent: Agent{Name: DefaultNodeName()}}
	errs := parseErrors(env.ParseWithOptions(&c, env.Options{Environment: environ}))
	if c.Agent.StateDir == "" {
		c.Agent.StateDir = filepath.Join(c.Dir, "agent")
	}
	if c.Hub.StateDir == "" {
		c.Hub.StateDir = filepath.Join(c.Dir, "hub")
	}
	if c.Control.StateDir == "" {
		c.Control.StateDir = filepath.Join(c.Dir, "control")
	}
	if c.Agent.Listen == "none" {
		c.Agent.Listen = ""
	}
	if c.Control.Listen == "none" {
		c.Control.Listen = ""
	}
	if c.Daemon.RouterListen == "none" {
		c.Daemon.RouterListen = ""
	}
	reported := map[string]bool{}
	for _, err := range errs {
		var ve ValidationError
		if errors.As(err, &ve) {
			reported[ve.Var] = true
		}
	}
	for _, err := range c.validate() {
		var ve ValidationError
		if errors.As(err, &ve) && !reported[ve.Var] {
			errs = append(errs, err)
		}
	}
	return c, errors.Join(errs...)
}

// problems collects ValidationErrors in the order they are found.
type problems []error

func (p *problems) bad(v, msg string) { *p = append(*p, ValidationError{v, msg}) }

// validate checks what a struct tag can't. Groups of checks run in a fixed
// order. Only the variables checked together through a map can come out in
// a different order from one run to the next.
func (c Config) validate() []error {
	var p problems
	c.validateBasics(&p)
	c.validateLimits(&p)
	c.validateAgentEngine(&p)
	c.validateUpdateAndHub(&p)
	c.validateControlAndNames(&p)
	c.validateBilling(&p)
	c.validateWeb(&p)
	return p
}

// validateBasics checks the config directory, logging, the Docker host and
// the intervals that must be positive.
func (c Config) validateBasics(p *problems) {
	if !filepath.IsAbs(c.Dir) {
		p.bad("DISPLACER_CONFIG_DIR", "must be an absolute path")
	}
	if c.Log.Format != "text" && c.Log.Format != "json" {
		p.bad("DISPLACER_LOG_FORMAT", "want text or json")
	}
	if h := c.Docker.Host; h != "" && !strings.HasPrefix(h, "unix://") && !strings.HasPrefix(h, "tcp://") {
		p.bad("DOCKER_HOST", "want unix:///path or tcp://host:port")
	}
	for v, d := range map[string]time.Duration{
		"DISPLACER_CONNECT_TIMEOUT": c.Daemon.ConnectTimeout,
		"DISPLACER_DISCOVER_EVERY":  c.Daemon.DiscoverEvery,
		"DISPLACER_STATS_EVERY":     c.Daemon.StatsEvery,
		"DISPLACER_READY_TIMEOUT":   c.Runtime.ReadyTimeout,
		"DISPLACER_REPO_POLL":       c.Agent.RepoPoll,
	} {
		if d <= 0 {
			p.bad(v, "must be positive")
		}
	}
	if c.Daemon.MemoryPressure < 0 || c.Daemon.MemoryPressure > 100 {
		p.bad("DISPLACER_MEMORY_PRESSURE", "want a percentage, 0 to 100 (0 is off)")
	}
}

// validateLimits checks the image cache, the event history, idle sleep and
// the per-owner and per-service resource limits.
func (c Config) validateLimits(p *problems) {
	if c.Agent.ImageCacheSize < 0 {
		p.bad("DISPLACER_IMAGE_CACHE_SIZE", "must not be negative (0 is no limit)")
	}
	if c.Events.MaxAge < 0 {
		p.bad("DISPLACER_EVENTS_MAX_AGE", "must not be negative (0 is no limit)")
	}
	if c.Events.MaxSize < 0 {
		p.bad("DISPLACER_EVENTS_MAX_SIZE", "must not be negative (0 is no limit)")
	}
	if c.Agent.SharedConnLimit < 1 {
		p.bad("DISPLACER_SHARED_CONN_LIMIT", "must be at least 1")
	}
	if c.Agent.ImageCacheAge < 0 {
		p.bad("DISPLACER_IMAGE_CACHE_AGE", "must not be negative (0 is no limit)")
	}
	if c.Agent.IdleSleep < 0 {
		p.bad("DISPLACER_IDLE_SLEEP", "must not be negative (0 never sleeps)")
	} else if c.Agent.IdleSleep > 0 && c.Agent.IdleSleep < time.Second {
		p.bad("DISPLACER_IDLE_SLEEP", "must be at least 1s (0 never sleeps)")
	}
	for v, n := range map[string]float64{
		"DISPLACER_OWNER_MEMORY": float64(c.Agent.OwnerMemory), "DISPLACER_OWNER_CPUS": c.Agent.OwnerCPUs,
		"DISPLACER_OWNER_CONTAINERS": float64(c.Agent.OwnerContainers),
	} {
		if n < 0 {
			p.bad(v, "must not be negative (0 is no cap)")
		}
	}
	if c.Agent.ServiceMemory <= 0 {
		p.bad("DISPLACER_SERVICE_MEMORY", "must be positive")
	} else if c.Agent.OwnerMemory > 0 && c.Agent.ServiceMemory > c.Agent.OwnerMemory {
		p.bad("DISPLACER_SERVICE_MEMORY", "must not be more than DISPLACER_OWNER_MEMORY, or no service without a limit could run")
	}
	if c.Agent.ServiceCPUs <= 0 {
		p.bad("DISPLACER_SERVICE_CPUS", "must be positive")
	} else if c.Agent.OwnerCPUs > 0 && c.Agent.ServiceCPUs > c.Agent.OwnerCPUs {
		p.bad("DISPLACER_SERVICE_CPUS", "must not be more than DISPLACER_OWNER_CPUS, or no service without a limit could run")
	}
	if c.Daemon.DBTemplateMaxAge < 0 {
		p.bad("DISPLACER_DB_TEMPLATE_MAX_AGE", "must not be negative (0 refreshes it for every copy)")
	}
}

// validateAgentEngine checks the agent's registry logins, its engine and
// what that engine needs, and the git transports its checkouts may use.
func (c Config) validateAgentEngine(p *problems) {
	if d := c.Agent.RegistryConfig; d != "" {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			p.bad("DISPLACER_REGISTRY_CONFIG", fmt.Sprintf("%q: want a directory holding config.json", d))
		}
	}
	switch c.Agent.Engine {
	case "docker":
	case "kubernetes":
		if c.Agent.PodAddr == "" {
			p.bad("DISPLACER_K8S_POD_IP", "the kubernetes engine needs the agent pod's IP (fieldRef status.podIP)")
		}
		if _, err := resource.ParseQuantity(c.Agent.VolumeSize); err != nil {
			p.bad("DISPLACER_K8S_VOLUME_SIZE", fmt.Sprintf("%q: want a size as Kubernetes writes it, e.g. 10Gi", c.Agent.VolumeSize))
		}
		if c.Agent.BuildKit != "" && c.Agent.PushRegistry == "" {
			p.bad("DISPLACER_K8S_PUSH_REGISTRY", "builds need a registry to push to (DISPLACER_K8S_BUILDKIT is set)")
		}
	default:
		p.bad("DISPLACER_AGENT_ENGINE", fmt.Sprintf("%q: want docker or kubernetes", c.Agent.Engine))
	}
	for _, a := range c.Agent.Advertise {
		if !advertisable(a) {
			p.bad("DISPLACER_AGENT_ADVERTISE", fmt.Sprintf("%q: want host or host:port, comma separated", a))
		}
	}
	for _, proto := range strings.Split(c.Agent.GitProtocols, ":") {
		if proto != "https" && proto != "http" && proto != "file" {
			p.bad("DISPLACER_GIT_PROTOCOLS", fmt.Sprintf("%q: want https, http or file, colon separated", c.Agent.GitProtocols))
			break
		}
	}
}

// validateUpdateAndHub checks the GitHub URLs, the release channel and
// the agent's hub token.
func (c Config) validateUpdateAndHub(p *problems) {
	for v, u := range map[string]string{"DISPLACER_GITHUB_API_URL": c.Hub.GitHubAPI, "DISPLACER_GITHUB_URL": c.Hub.GitHubWeb} {
		if pu, err := url.Parse(u); err != nil || (pu.Scheme != "https" && pu.Scheme != "http") || pu.Host == "" {
			p.bad(v, fmt.Sprintf("%q: want an http(s) URL", u))
		}
	}
	if u := c.Update.URL; u != "" {
		if err := selfupdate.CheckURL(u); err != nil {
			p.bad("DISPLACER_UPDATE_URL", err.Error())
		}
	}
	if _, err := release.ParseKeys(strings.Join(c.Update.Keys, ",")); err != nil {
		p.bad("DISPLACER_UPDATE_KEYS", fmt.Sprintf("want minisign public keys (the base64 line of a .pub file), comma separated: %v", err))
	}
	if c.Update.Every < time.Minute {
		p.bad("DISPLACER_UPDATE_EVERY", "must be at least 1m")
	}
	if c.Agent.Hub != "" && c.Agent.HubToken == "" {
		p.bad("DISPLACER_HUB_TOKEN", "is required with DISPLACER_HUB")
	}
	if fp := c.Agent.HubFingerprint; fp != "" && !hexFingerprint.MatchString(fp) {
		p.bad("DISPLACER_HUB_FINGERPRINT", "want the hub's 64 hex digit certificate fingerprint, as `displacer hub` prints it")
	}
	if s := c.Agent.Provision; s != "" {
		if _, err := provision.Parse(s); err != nil {
			p.bad("DISPLACER_AGENT_PROVISION", err.Error()+": copy it whole from `displacer machine new`")
		}
	}
}

// validateControlAndNames checks the control plane's certificates and
// listener, every node name, and the host router's address.
func (c Config) validateControlAndNames(p *problems) {
	if c.Control.CertTTL <= 0 || c.Control.CertTTL > 25*time.Hour {
		p.bad("DISPLACER_CONTROL_CERT_TTL", "want a duration above 0 and at most 25h")
	}
	if a := c.Control.Listen; a != "" {
		if _, _, err := net.SplitHostPort(a); err != nil {
			p.bad("DISPLACER_CONTROL_LISTEN", fmt.Sprintf("%q: want host:port, like :7444, or none", a))
		}
	}
	for v, name := range map[string]string{"DISPLACER_NODE": c.Daemon.Node, "DISPLACER_AGENT_NAME": c.Agent.Name, "DISPLACER_HUB_NAME": c.Hub.Name,
		"DISPLACER_CONTROL_NAME": c.Control.Name} {
		if name != "" && !validNodeName(name) {
			p.bad(v, fmt.Sprintf("%q: use lowercase letters, digits and dashes", name))
		}
	}
	if msg := checkRouterListen(c.Daemon.RouterListen); msg != "" {
		p.bad("DISPLACER_ROUTER_LISTEN", msg)
	}
}

// checkRouterListen accepts "" (no router) or a loopback host:port. An
// empty host means 127.0.0.1: the router never listens on the LAN.
func checkRouterListen(addr string) string {
	if addr == "" {
		return ""
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Sprintf("%q: want host:port, like 127.0.0.1:7480, or none", addr)
	}
	if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
		return fmt.Sprintf("%q: port must be 1-65535", addr)
	}
	if host != "" && host != "localhost" {
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			return fmt.Sprintf("%q: must be a loopback address", addr)
		}
	}
	return ""
}

// RouterAddr is the address the host router listens on, with an empty host
// made 127.0.0.1; "" when there is no router.
func (c Config) RouterAddr() string {
	host, port, err := net.SplitHostPort(c.Daemon.RouterListen)
	if err != nil {
		return ""
	}
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// parseErrors turns the env library's errors, which name struct fields, into
// ValidationErrors that name the variable.
func parseErrors(err error) []error {
	if err == nil {
		return nil
	}
	var agg env.AggregateError
	if !errors.As(err, &agg) {
		return []error{err}
	}
	vars := envVars(reflect.TypeFor[Config]())
	var errs []error
	for _, e := range agg.Errors {
		var pe env.ParseError
		if errors.As(e, &pe) && vars[pe.Name] != "" {
			errs = append(errs, ValidationError{vars[pe.Name], parseHint(pe)})
			continue
		}
		errs = append(errs, e)
	}
	return errs
}

// parseHint is the message for a value the env library couldn't parse: a
// hint at the expected form for durations, log levels and sizes, otherwise
// the library's own error.
func parseHint(pe env.ParseError) string {
	switch pe.Type {
	case reflect.TypeFor[time.Duration]():
		return "want a duration like 30s or 2m"
	case reflect.TypeFor[slog.Level]():
		return "want DEBUG, INFO, WARN or ERROR"
	case reflect.TypeFor[ByteSize]():
		return "want a size like 20GB or 512MB, or 0"
	}
	return pe.Err.Error()
}

// envVars maps each struct field name in t (recursively) to its env tag.
// Only fields that can fail to parse matter, and their names are unique.
func envVars(t reflect.Type) map[string]string {
	m := map[string]string{}
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Type.Kind() == reflect.Struct && f.Tag.Get("env") == "" {
			for k, v := range envVars(f.Type) {
				m[k] = v
			}
			continue
		}
		if v := f.Tag.Get("env"); v != "" {
			m[f.Name] = v
		}
	}
	return m
}

// validNodeName reports a name that is safe inside container and network names.
func validNodeName(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return s != ""
}

// hexFingerprint is a certificate fingerprint as displacer prints it.
var hexFingerprint = regexp.MustCompile(`^[0-9a-f]{64}$`)

// advertisable says whether a is a host or host:port an agent may
// advertise: no scheme, path or empty host, and a port from 1 to 65535.
func advertisable(a string) bool {
	host, port, err := net.SplitHostPort(a)
	if err != nil {
		host, port = strings.Trim(a, "[]"), ""
	}
	if host == "" || strings.ContainsAny(host, "/ ") || strings.Contains(a, "://") {
		return false
	}
	if port == "" {
		return true
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n < 65536
}
