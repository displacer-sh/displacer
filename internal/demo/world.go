package demo

// The default world's figures are one consistent set: every page shows the
// same machines, projects and counts. Figures for This Mac are what its
// container engine was given (8 cores, 12 GB), not the laptop's hardware.

// localNode is This Mac's node name in every world but the lone ones.
const localNode = "laptop"

// machine is one of this person's machines.
type machine struct {
	name, host, link  string // link: local, p2p, direct, relay
	cores, gb         float64
	coresUsed, gbUsed float64
}

// machines are This Mac first, then the person's four servers.
var machines = []machine{
	{localNode, "apple", "local", 8, 12, 2.2, 9.4},
	{"devbox", "apple", "p2p", 12, 32, 4.9, 21.8},
	{"edge-fra", "digitalocean", "direct", 4, 8, 2.2, 6.1},
	{"hetzner-1", "hetzner", "p2p", 16, 64, 12.3, 41.6},
	{"hetzner-2", "hetzner", "relay", 16, 64, 2.0, 10.1},
}

// place is where a project's base runs: containers, cores and GB on a machine.
type place struct {
	machine   string
	n         int
	cores, gb float64
}

// project is one of the twenty: its running containers by machine (base and
// own copies together), worktrees active of all, and MCP calls' seed.
type project struct {
	name          string
	places        []place
	active, total int
	seed          int
}

// projects are the twenty, in the order the pages list them.
var projects = []project{
	{"atlas", []place{{"hetzner-1", 15, 5.8, 22.4}, {"devbox", 3, .9, 4.2}, {localNode, 1, .3, .4}}, 4, 7, 9},
	{"shop", []place{{"devbox", 8, 2.4, 6.3}, {localNode, 4, .6, 1.1}, {"edge-fra", 3, .6, 1.4}, {"hetzner-1", 3, .3, 1.3}}, 4, 9, 11},
	{"notes-api", []place{{"hetzner-1", 9, 2.1, 6.8}, {"devbox", 2, .8, 2.6}, {localNode, 1, .1, .2}}, 2, 4, 6},
	{"ingest", []place{{"hetzner-1", 10, 3.0, 7.8}}, 3, 3, 5},
	{"metrics", []place{{"devbox", 4, 1.3, 4.4}, {"edge-fra", 3, .9, 2.6}}, 1, 2, 3},
	{"pantry", []place{{"devbox", 3, .3, 1.1}}, 1, 2, 2},
	{"ledger", []place{{"hetzner-2", 4, 1.6, 8.9}}, 1, 3, 2},
	{"relay", []place{{"edge-fra", 2, .2, .6}}, 1, 1, 0},
	{"forms", []place{{localNode, 3, .2, .9}}, 1, 2, 0},
	{"scheduler", []place{{"hetzner-1", 4, .9, 3.0}}, 2, 2, 0},
	{"docs", []place{{localNode, 2, .2, .5}}, 1, 1, 0},
	{"auth", []place{{"devbox", 1, .2, .8}}, 1, 1, 0},
	{"webhooks", []place{{"edge-fra", 2, .3, .4}}, 1, 1, 0},
	{"kiosk", nil, 0, 2, 0},
	{"mailer", nil, 0, 1, 0},
	{"billing-ui", []place{{localNode, 2, .3, .7}}, 1, 1, 0},
	{"cron", []place{{"edge-fra", 1, .1, .2}}, 1, 1, 0},
	{"geo", nil, 0, 1, 0},
	{"export", nil, 0, 2, 0},
	{"sandbox", nil, 0, 1, 0},
}

// pinned are the person's pins, in their order.
var pinned = []string{"shop", "atlas", "pantry"}

// fork is a service a worktree runs its own copy of; busy is what displacer is
// doing to it now.
type fork struct {
	project, branch, service, machine, busy string
}

// forks are every worktree's own copies: twelve in all.
var forks = []fork{
	{"atlas", "feat/rerank", "qdrant", "devbox", "moving to hetzner-1"},
	{"atlas", "feat/rerank", "api", "hetzner-1", ""},
	{"atlas", "fix/tiles", "web", localNode, ""},
	{"shop", "fix/cart-total", "web", "devbox", "rebuilding"},
	{"shop", "fix/cart-total", "api", "devbox", ""},
	{"shop", "feat/billing", "worker", "edge-fra", ""},
	{"notes-api", "feat/search", "db", "hetzner-1", "copying"},
	{"notes-api", "feat/search", "search", "hetzner-1", ""},
	{"ingest", "feat/backfill", "worker", "hetzner-1", ""},
	{"ingest", "fix/dedupe", "worker", "hetzner-1", ""},
	{"metrics", "feat/alerts", "api", "devbox", ""},
	{"scheduler", "fix/drift", "worker", "hetzner-1", ""},
}

// agent is a coding agent at work in a worktree, for minutes.
type agent struct {
	client, project, branch string
	minutes                 int
}

// agents are the five coding agents at work.
var agents = []agent{
	{"claude-code", "atlas", "feat/rerank", 12},
	{"codex-mcp-client", "atlas", "fix/tiles", 41},
	{"cursor", "shop", "fix/cart-total", 22},
	{"copilot", "notes-api", "feat/search", 7},
	{"claude-code", "ingest", "feat/backfill", 64},
}

// branches name the worktrees that no fork or agent names.
var branches = []string{"feat/billing", "feat/invoices-pdf", "chore/deps-bump", "fix/login", "feat/export", "fix/flaky-test",
	"chore/lint", "feat/dark-mode", "fix/timeout"}

// services name a base's services, in order; images give them marks.
var services = []string{"web", "api", "db", "cache", "search", "worker", "queue", "mail", "pdf", "qdrant", "embedder", "reranker",
	"gateway", "scheduler", "metrics", "auth", "storage", "proxy", "notifier", "exporter"}

// images are the services' images, where one has a recognizable mark.
var images = map[string]string{"web": "nginx:1.27", "db": "postgres:16", "cache": "redis:7", "search": "getmeili/meilisearch:v1.8",
	"queue": "rabbitmq:3", "mail": "axllent/mailpit", "qdrant": "qdrant/qdrant", "storage": "minio/minio", "proxy": "nginx:1.27"}

// teamServers are team acme's servers (232 cores, 464 GB).
var teamServers = []struct {
	name, host              string
	cores, free, gb, gbFree float64
}{
	{"bench-1", "hetzner", 32, 28, 64, 52}, {"build-1", "linux", 32, 20, 64, 27}, {"mac-farm-2", "apple", 16, 14, 32, 22},
	{"stage-db", "linux", 16, 13, 32, 20}, {"pg-shared", "linux", 16, 12, 32, 18}, {"mac-farm-1", "apple", 16, 11, 32, 20},
	{"ci-east-2", "aws", 16, 9, 32, 14}, {"scratch", "linux", 8, 7.8, 16, 14}, {"edge-ams", "hetzner", 8, 7.3, 16, 13},
	{"ml-a10", "aws", 32, 6.1, 64, 8}, {"kafka-lab", "linux", 8, 5.9, 16, 10}, {"search-1", "linux", 8, 5.5, 32, 10},
	{"ci-west-1", "googlecloud", 16, 4.5, 16, 4}, {"edge-sfo", "digitalocean", 4, 3.8, 8, 2}, {"redis-pool", "linux", 4, 3.4, 8, 2},
}
