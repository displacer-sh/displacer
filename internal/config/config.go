// Package config is the one place displacer reads its environment. Every
// variable the binary honors is named here, with its default, and Load fails
// fast on a value that can't be right rather than letting a component find
// out later. .env.example documents the same list for a person.
//
// Precedence, highest first: a command-line flag, the process environment,
// the env file (see EnvFile), then the defaults below.
//
// The struct tags are read by github.com/caarlos0/env; Load adds the
// defaults that depend on the machine and the checks a tag can't express.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	units "github.com/docker/go-units"
)

// Config is everything the environment decides. Load fills in every default,
// so a Config that didn't come from Load is incomplete.
type Config struct {
	// Dir holds this machine's displacer state: its team, the hub, the daemon's
	// socket, log and project list. Default: DefaultDir.
	Dir string `env:"DISPLACER_CONFIG_DIR"`

	Log     Log
	Docker  Docker
	Agent   Agent
	Update  Update
	Hub     Hub
	Control Control
	Daemon  Daemon
	Runtime Runtime
	Events  Events
	Billing Billing
	Web     Web
}

// Events is the history of what displacer did, kept in EventsDir as JSON lines.
type Events struct {
	// MaxAge and MaxSize limit the history kept on disk; the oldest events
	// go when either is reached. 0 is no limit.
	MaxAge  time.Duration `env:"DISPLACER_EVENTS_MAX_AGE" envDefault:"720h"`
	MaxSize ByteSize      `env:"DISPLACER_EVENTS_MAX_SIZE" envDefault:"64MB"`
	// Stdout also prints each event to stdout as a JSON line, for people
	// who collect logs themselves.
	Stdout bool `env:"DISPLACER_EVENTS_STDOUT" envDefault:"false"`
}

// Log is how displacer logs.
type Log struct {
	Level  slog.Level `env:"DISPLACER_LOG_LEVEL" envDefault:"INFO"`  // DEBUG, INFO, WARN or ERROR
	Format string     `env:"DISPLACER_LOG_FORMAT" envDefault:"text"` // text or json
}

// Docker is the engine this machine's node runs containers on.
type Docker struct {
	// Host is unix:// or tcp://. Empty finds a local socket: OrbStack,
	// Docker Desktop, Colima, then /var/run/docker.sock.
	Host string `env:"DOCKER_HOST"`
}

// Agent is `displacer agent`, the process on a server that accepts laptops.
type Agent struct {
	// Listen is where laptops and other agents connect; "none" (or the
	// --listen "" flag) listens nowhere, for an agent reached via a hub.
	Listen string `env:"DISPLACER_AGENT_LISTEN" envDefault:":7443"`
	// Advertise is where laptops may reach this agent, as host[:port]
	// (the listen port by default), comma separated, best first. Laptops
	// try these when the address they saved stops answering, and save the
	// one that works. Empty lists this machine's network interfaces'
	// addresses. Set it where those aren't reachable, such as a VM behind
	// its host's port forwarding: the host's name (studio.local) or address.
	Advertise []string `env:"DISPLACER_AGENT_ADVERTISE" envSeparator:","`
	Name      string   `env:"DISPLACER_AGENT_NAME"`  // this server's node name; default DefaultNodeName
	StateDir  string   `env:"DISPLACER_AGENT_STATE"` // its key, certificate and team; default Dir/agent
	// Hub is a hub to join (host:port), so nodes can reach this agent
	// without it listening. HubToken is the hub's token.
	Hub      string `env:"DISPLACER_HUB"`
	HubToken string `env:"DISPLACER_HUB_TOKEN"`
	// HubFingerprint, if set, is the hub's certificate fingerprint, so the
	// agent checks the hub against it instead of trusting it on first use
	// (`displacer machine new` writes it).
	HubFingerprint string `env:"DISPLACER_HUB_FINGERPRINT"`
	// Provision is the one-time join credential `displacer machine new`
	// made for this server (internal/provision). With it the agent waits
	// on the hub for the laptop that made it, joins that team, then
	// removes it from its env file. Empty: the agent prints a join code.
	Provision string `env:"DISPLACER_AGENT_PROVISION"`
	// ImageCacheSize and ImageCacheAge budget the images the agent pulled
	// ahead of time for laptops (warming): once no container uses them, the
	// least recently wanted are pruned while they take more than
	// ImageCacheSize, and any not wanted for ImageCacheAge. 0 is no limit.
	// Images a container uses, and images it didn't warm, are never pruned.
	ImageCacheSize ByteSize      `env:"DISPLACER_IMAGE_CACHE_SIZE" envDefault:"20GB"`
	ImageCacheAge  time.Duration `env:"DISPLACER_IMAGE_CACHE_AGE" envDefault:"336h"`
	// IdleSleep stops a service container nothing has used for this long,
	// keeping its volumes and proxies; the next connection starts it again.
	// 0 never does.
	IdleSleep time.Duration `env:"DISPLACER_IDLE_SLEEP" envDefault:"2h"`
	// OwnerMemory, OwnerCPUs and OwnerContainers cap what one owner (one
	// laptop) may run here: the memory and CPU limits of its awake
	// service containers, and how many it has, asleep ones included. 0 is
	// no cap.
	OwnerMemory     ByteSize `env:"DISPLACER_OWNER_MEMORY" envDefault:"0"`
	OwnerCPUs       float64  `env:"DISPLACER_OWNER_CPUS" envDefault:"0"`
	OwnerContainers int      `env:"DISPLACER_OWNER_CONTAINERS" envDefault:"0"`
	// ServiceMemory and ServiceCPUs are the limits a container gets when
	// its service names none (deploy.resources.limits, mem_limit, cpus)
	// while OwnerMemory or OwnerCPUs is set.
	ServiceMemory ByteSize `env:"DISPLACER_SERVICE_MEMORY" envDefault:"1GB"`
	ServiceCPUs   float64  `env:"DISPLACER_SERVICE_CPUS" envDefault:"1"`
	// SharedConnLimit caps each team member's connections to a shared
	// database server on this agent (their role's CONNECTION LIMIT).
	SharedConnLimit int `env:"DISPLACER_SHARED_CONN_LIMIT" envDefault:"20"`
	// RepoPoll is how often the agent asks GitHub where each repo's
	// branch is. Nothing announces pushes, so this is how soon a push
	// reaches a checkout.
	RepoPoll time.Duration `env:"DISPLACER_REPO_POLL" envDefault:"1m"`
	// GitProtocols are the git transports a checkout may use, colon
	// separated: https, or https:file for a local test repo.
	GitProtocols string `env:"DISPLACER_GIT_PROTOCOLS" envDefault:"https"`
	// RegistryConfig is a docker config directory (it holds config.json,
	// as DOCKER_CONFIG does) whose logins this agent pulls private images
	// with, for everyone who may run here. "" gives it none: it pulls
	// anonymously, or with a team's registry environment.
	RegistryConfig string `env:"DISPLACER_REGISTRY_CONFIG"`
	// Engine is what runs services here: docker (the Docker Engine at
	// DOCKER_HOST) or kubernetes (the cluster the agent runs in).
	Engine string `env:"DISPLACER_AGENT_ENGINE" envDefault:"docker"`
	// Kubeconfig is a kubeconfig file for the kubernetes engine; empty
	// uses the agent pod's service account.
	Kubeconfig string `env:"DISPLACER_K8S_KUBECONFIG"`
	// PodAddr is the agent pod's IP (the downward API's status.podIP):
	// stand-ins in the cluster forward to the agent there.
	PodAddr string `env:"DISPLACER_K8S_POD_IP"`
	// Namespace is the agent's own namespace (the downward API's
	// metadata.namespace), which every instance's NetworkPolicy lets in.
	// Empty: the service account's namespace in the cluster.
	Namespace string `env:"DISPLACER_K8S_NAMESPACE"`
	// VolumeSize is what a named volume's claim asks for, as Kubernetes
	// writes it (10Gi), when its x-displacer.size is unset: also the
	// least a volume copied in gets.
	VolumeSize string `env:"DISPLACER_K8S_VOLUME_SIZE" envDefault:"10Gi"`
	// StorageClass is the volumes' storage class; empty is the cluster's
	// default.
	StorageClass string `env:"DISPLACER_K8S_STORAGE_CLASS"`
	// BuildKit is the buildkitd the kubernetes engine builds with, the
	// agent pod's sidecar in deploy/kubernetes/agent.yaml. Empty: no builds.
	BuildKit string `env:"DISPLACER_K8S_BUILDKIT"`
	// PushRegistry is where built images go, as the agent and BuildKit
	// reach it; PullRegistry is the same registry as the cluster's nodes
	// reach it (empty: PushRegistry). InsecureRegistry pushes over HTTP.
	PushRegistry     string `env:"DISPLACER_K8S_PUSH_REGISTRY"`
	PullRegistry     string `env:"DISPLACER_K8S_PULL_REGISTRY"`
	InsecureRegistry bool   `env:"DISPLACER_K8S_INSECURE_REGISTRY"`
	// Registry is the build registry's Deployment in the agent's
	// namespace. The agent gives it a login: a password kept in its state,
	// written as htpasswd to the Secret <Registry>-login. Empty: the
	// registry takes pushes and pulls with no login.
	Registry string `env:"DISPLACER_K8S_REGISTRY"`
	// JoinSecret is the Secret in the agent's namespace that holds
	// DISPLACER_AGENT_PROVISION (`displacer machine new --format
	// kubernetes` makes it). Once the agent is in a team it deletes that
	// key from the Secret, since it's spent. Empty: it only logs that the
	// key should go.
	JoinSecret string `env:"DISPLACER_K8S_JOIN_SECRET"`
}

// Update is an agent replacing itself with a channel's signed releases
// (internal/selfupdate). An agent that updates itself keeps a fleet of
// servers current without anyone logging in to each one.
type Update struct {
	// URL is the release channel's manifest (https, or http to a loopback
	// address for a test channel); its signature is URL + ".minisig".
	// Empty, the default, never updates. The laptop daemon reads it for the
	// Mac app's updates too, and a release build reads the public releases
	// when it's empty (daemon.appChannel).
	URL string `env:"DISPLACER_UPDATE_URL"`
	// Keys are minisign public keys the agent trusts besides the ones
	// built in, comma separated: for a key rotation, or a build with none.
	Keys []string `env:"DISPLACER_UPDATE_KEYS" envSeparator:","`
	// Every is how often the agent checks the channel. SIGUSR1 checks now.
	Every time.Duration `env:"DISPLACER_UPDATE_EVERY" envDefault:"6h"`
}

// Hub is `displacer hub`: a rendezvous and relay with no Docker.
type Hub struct {
	Listen   string `env:"DISPLACER_HUB_LISTEN" envDefault:":7443"` // TCP, for nodes
	STUN     string `env:"DISPLACER_HUB_STUN" envDefault:":3478"`   // UDP, for hole punching
	Name     string `env:"DISPLACER_HUB_NAME" envDefault:"hub"`
	StateDir string `env:"DISPLACER_HUB_STATE"` // its key, token and name pins; default Dir/hub
	// Shared marks a hub that serves more than one team, as a hosted hub
	// does. It then takes no update asks from members: it follows its
	// release channel on its own.
	Shared bool `env:"DISPLACER_HUB_SHARED"`
	// GitHubAPI is GitHub's REST API, for GitHub Enterprise Server: where
	// a team's servers mint tokens with the team's own GitHub App.
	GitHubAPI string `env:"DISPLACER_GITHUB_API_URL" envDefault:"https://api.github.com/"`
	// GitHubWeb is GitHub's site, where a team's GitHub App is created.
	GitHubWeb string `env:"DISPLACER_GITHUB_URL" envDefault:"https://github.com"`
}

// Control is `displacer control`, a team control plane run as its own service.
// It joins a hub with the agent's DISPLACER_HUB and DISPLACER_HUB_TOKEN.
type Control struct {
	// Listen is where devices and machines connect; "none" listens
	// nowhere, for a control plane reached only through a hub.
	Listen string `env:"DISPLACER_CONTROL_LISTEN" envDefault:":7444"`
	Name   string `env:"DISPLACER_CONTROL_NAME" envDefault:"control"`
	// StateDir holds its TLS identity, trust key and control.db; default
	// Dir/control.
	StateDir string `env:"DISPLACER_CONTROL_STATE"`
	// CertTTL is how long the certificates it issues last; at most 25h.
	CertTTL time.Duration `env:"DISPLACER_CONTROL_CERT_TTL" envDefault:"15m"`
	// DatabaseURL is a Postgres database (postgres://…) holding the
	// control plane's store and every table of the cloud's web app. Empty
	// keeps control.db, SQLite, in StateDir, and serves no web app.
	DatabaseURL string `env:"DISPLACER_DATABASE_URL"`
}

// Daemon is `displacer daemon`, the per-user process on a laptop.
type Daemon struct {
	// Node overrides this machine's node name. Empty uses the name saved
	// when joining, then one derived from the hostname.
	Node string `env:"DISPLACER_NODE"`
	// ConnectTimeout is how long bringing a project up waits for its agent.
	ConnectTimeout time.Duration `env:"DISPLACER_CONNECT_TIMEOUT" envDefault:"20s"`
	// DiscoverEvery is how often running bases are checked for new and
	// removed git worktrees.
	DiscoverEvery time.Duration `env:"DISPLACER_DISCOVER_EVERY" envDefault:"3s"`
	// StatsEvery is how often the daemon samples every machine's Docker
	// engine and the proxies' traffic, for the app's charts.
	StatsEvery time.Duration `env:"DISPLACER_STATS_EVERY" envDefault:"2s"`
	// MemoryPressure is the share of this machine's Docker memory, in
	// percent, above which displacer advises moving services to a server;
	// 0 turns that advice off.
	MemoryPressure int `env:"DISPLACER_MEMORY_PRESSURE" envDefault:"80"`
	// AutoMove lets the daemon carry out memory-pressure advice itself, one
	// service at a time, instead of only advising it.
	AutoMove bool `env:"DISPLACER_AUTO_MOVE" envDefault:"false"`
	// RouterListen is where the host router serves
	// <service>.<instance>.<project>.localhost; "none" (or "") serves
	// nowhere. Only loopback addresses are allowed.
	RouterListen string `env:"DISPLACER_ROUTER_LISTEN" envDefault:"127.0.0.1:7480"`

	// DBTemplateMaxAge is how old the snapshot of a base's database may be
	// when a worktree's copy (x-displacer.database mode copy) is made from
	// it; an older one is refreshed from the base first.
	DBTemplateMaxAge time.Duration `env:"DISPLACER_DB_TEMPLATE_MAX_AGE" envDefault:"5m"`
}

// Runtime is how a node runs containers, on laptops and servers alike.
type Runtime struct {
	// ReadyTimeout bounds the wait for a started container to become
	// healthy.
	ReadyTimeout time.Duration `env:"DISPLACER_READY_TIMEOUT" envDefault:"3m"`
	// ProxyImage is the image displacer's own containers run (proxies,
	// volume helpers, stopping a run). It needs sh, socat, tr and grep. The
	// default is engine.DefaultHelperImage, pinned by digest.
	ProxyImage string `env:"DISPLACER_PROXY_IMAGE" envDefault:"ghcr.io/displacer-sh/helper:1.8.1.3-r1-alpine3.25.1-source1@sha256:f36ac7df95d6b47292062843e368effe21f730dba9486c0f676706136031899d"`
}

// ByteSize is a size such as 20GB, 512MiB or 0 (binary units: 1GB is
// 1024 MB).
type ByteSize int64

// UnmarshalText parses a size for the env library.
func (b *ByteSize) UnmarshalText(text []byte) error {
	n, err := units.RAMInBytes(string(text))
	if err != nil {
		return fmt.Errorf("byte size %q: %w", text, err)
	}
	*b = ByteSize(n)
	return nil
}

// SocketPath is where the daemon serves its control API.
func (c Config) SocketPath() string { return filepath.Join(c.Dir, "ctl.sock") }

// DaemonLogPath is where a daemon started in the background writes its log.
func (c Config) DaemonLogPath() string { return filepath.Join(c.Dir, "daemon.log") }

// EventsDir holds the event history (internal/eventlog).
func (c Config) EventsDir() string { return filepath.Join(c.Dir, "events") }

// RegistryPath is the daemon's list of running projects, read at startup.
func (c Config) RegistryPath() string { return filepath.Join(c.Dir, "projects.json") }

// DefaultDir is ~/.config/displacer (also on macOS, where tools like this live
// there rather than in Application Support). A system service with no home
// directory, such as an agent under systemd, gets /var/lib/displacer.
func DefaultDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "/var/lib/displacer"
	}
	return filepath.Join(home, ".config", "displacer")
}

// DefaultNodeName derives a name usable in container names from the
// hostname: its first label, lowercased, with anything but letters, digits
// and dashes dropped. When that leaves nothing, including when the hostname
// can't be read, the name is "local".
func DefaultNodeName() string {
	h, _ := os.Hostname()
	h = strings.ToLower(strings.Split(h, ".")[0])
	var b strings.Builder
	for _, r := range h {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "local"
	}
	return b.String()
}
