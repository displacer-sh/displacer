package mcp

import (
	"context"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/instance"
)

// callTimeout bounds one tool call; placements build and wait for health.
const callTimeout = 10 * time.Minute

// overlayWait is how long a call waits for its worktree's overlay to start.
const overlayWait = 10 * time.Second

// where is the argument every tool takes: which checkout the call is for.
// A client starts the server once, often at the main checkout, and may then
// work in a worktree the server can't see.
type where struct {
	Directory string `json:"directory,omitempty" jsonschema:"Absolute path of the directory you are working in. Always give it in a git worktree: without it the call acts on the checkout this server was started in, which may be the shared base."`
}

// directory lets handler read the argument from any tool's.
func (w where) directory() string { return w.Directory }

// located is any tool's arguments.
type located interface{ directory() string }

// statusArgs is the argument list of tools that take nothing else.
type statusArgs struct{ where }

// serviceArgs are the arguments of tools that act on one service.
type serviceArgs struct {
	where
	Service string `json:"service" jsonschema:"Service name from the compose file."`
}

// placeArgs are displacer_shift's arguments.
type placeArgs struct {
	where
	Service   string `json:"service" jsonschema:"Service name from the compose file."`
	Placement string `json:"placement"`
}

// forkArgs are displacer_fork's arguments. Placement is optional.
type forkArgs struct {
	where
	Service   string `json:"service" jsonschema:"Service name from the compose file."`
	Placement string `json:"placement,omitempty"`
}

// logsArgs are displacer_logs' arguments.
type logsArgs struct {
	where
	Service string `json:"service" jsonschema:"Service name from the compose file."`
	Tail    int    `json:"tail,omitempty" jsonschema:"Lines to return (default 200)."`
}

// runArgs are displacer_run's arguments.
type runArgs struct {
	where
	Service string   `json:"service" jsonschema:"Service name from the compose file."`
	Command []string `json:"command" jsonschema:"The command and its arguments, one per item, as exec runs them: [\"go\", \"test\", \"./...\"]. Use [\"sh\", \"-c\", \"...\"] for a shell."`
	Workdir string   `json:"workdir,omitempty" jsonschema:"Directory in the container to run in (default: the container's own)."`
	Env     []string `json:"env,omitempty" jsonschema:"Environment variables to add, each as KEY=VALUE."`
}

// offlineArgs are displacer_offline's arguments. Scope is optional.
type offlineArgs struct {
	where
	Scope string `json:"scope,omitempty" jsonschema:"What comes when worktrees run forks: base (the base only), worktree (the base and this worktree) or all (every worktree). Leave it out to get the choices and what each brings."`
}

// tools holds what every tool handler needs.
type tools struct {
	cl  *daemon.Client
	dir string
}

// project is the project directory a call is for: the server's own, in the
// checkout the caller works in.
func (t tools) project(dir string) string { return instance.InCheckout(t.dir, dir) }

// addTools registers every tool on s: status, placement and logs here,
// the worktree tools in [addWorktreeTools] and the intent tools in
// [addIntentTools]. A tool's description is what the
// coding agent reads to decide when to call it.
func addTools(s *mcp.Server, t tools) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "displacer_status",
		Description: "List the project's services: which node each runs on (this machine, or a shared " +
			"container server, by name), the nodes in use and how they are linked, container state, ports, localhost routes, whether it builds from source or " +
			"bind-mounts code, plus recent displacer events. Call this before changing placements. In a git " +
			"worktree this is the worktree's overlay: services marked forked run this worktree's code; the " +
			"others are the shared base's (built from the main checkout). Each HTTP service has a `url` " +
			"(http://<service>.<instance>.<project>.localhost:<port> through displacer's host router) and " +
			"`hostPorts` (localhost ports for any client). The env file it names holds the same addresses as " +
			"<SERVICE>_URL and <SERVICE>_PORT_<port> lines: source it before starting a dev server or tests " +
			"in this worktree so they use this worktree's services.",
		Annotations: readOnly,
	}, handler(t, t.status))
	mcp.AddTool(s, &mcp.Tool{
		Name: "displacer_shift",
		Description: "Move a service to a node: `local` (this machine), `remote` (the project's default server) " +
			"or any team machine by name. Its address does not change: other containers still " +
			"reach it by service name and this machine still reaches it on the same localhost port, so no config " +
			"changes are needed. Run a service `local` when you are editing its code or need bind mounts or a " +
			"debugger; run it `remote` when you are not changing it, to free this machine's CPU and memory. " +
			"Services that bind-mount host paths can only run locally. A service's named volumes move with it " +
			"(it pauses while they copy). Placing a service where it already runs rebuilds and restarts it. " +
			"Blocks until healthy.",
		InputSchema: placementSchema[placeArgs](),
		Annotations: moves,
	}, handler(t, t.place))
	mcp.AddTool(s, &mcp.Tool{
		Name: "displacer_offline",
		Description: "Bring this project's services to this machine, e.g. when the user is about to go offline " +
			"or a server stopped answering. Other projects stay where they are. When the project's worktrees run " +
			"forks of their own, a call without scope moves nothing and returns the choices (base, worktree, all), " +
			"each with the containers and memory limits it would bring here: ask the user, then call again with " +
			"their scope. Servers that answer hand services over with their data; services on servers that don't " +
			"answer start here on this machine's copy of their volumes, or empty ones (their data stays on the " +
			"server). Addresses don't change. Reports what moved.",
		InputSchema: offlineSchema(),
		Annotations: everything,
	}, handler(t, t.offline))
	mcp.AddTool(s, &mcp.Tool{
		Name: "displacer_online",
		Description: "Send each of this project's services that displacer_offline brought to this machine back to the server it came " +
			"from, taking this machine's (newer) data; the server's older copy is kept. Servers that still don't " +
			"answer keep their services here. Reports what moved.",
		Annotations: everything,
	}, handler(t, t.online))
	mcp.AddTool(s, &mcp.Tool{
		Name:        "displacer_redeploy",
		Description: "Rebuild (if the service builds from source) and restart a service where it currently runs.",
		Annotations: redeploys,
	}, handler(t, t.redeploy))
	addWorktreeTools(s, t)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "displacer_logs",
		Description: "Recent stdout/stderr of a service, wherever it runs.",
		Annotations: readOnly,
	}, handler(t, t.logs))
	mcp.AddTool(s, &mcp.Tool{
		Name: "displacer_run",
		Description: "Run a command in a service's running container, wherever it runs (this machine or a " +
			"server), and get its exit status and output: tests, a migration, a one-off script. Use it when the " +
			"command needs the service's own environment, Linux, or the machine it was moved to; run what " +
			"builds natively here (go test, npm test) directly instead, which is faster. A sleeping service is " +
			"woken first. A non-zero exit is reported, not an error. Output keeps the last 32 KiB of each stream.",
		Annotations: everything, // the command may change anything the service holds
	}, handler(t, t.run))
	addIntentTools(s, t)
}

// addWorktreeTools registers the tools that choose which of a worktree's
// services run its own code: fork, unfork and sync.
func addWorktreeTools(s *mcp.Server, t tools) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "displacer_fork",
		Description: "In a git worktree: run this worktree's own copy of a service, built from this worktree's " +
			"code, instead of the shared base's. Fork the services you change, plus the ones you call them " +
			"through (for example the API in front of a changed worker), so requests reach your code. Inside the " +
			"worktree's overlay the service keeps its name; a forked service with published ports gets its own " +
			"localhost port, and an HTTP service its own hostname (both in the result and in displacer_status), " +
			"since the base keeps the compose ports. " +
			"Don't fork a database server to get your own data: the worktree already has its own database on " +
			"the base's server (a copy of the base's by default; x-displacer.database.mode says), and displacer_status " +
			"lists it. Forking a service with volumes, a database server included, starts it with empty " +
			"volumes. Placement defaults to remote. Blocks until healthy.",
		InputSchema: placementSchema[forkArgs](),
		Annotations: moves,
	}, handler(t, t.fork))
	mcp.AddTool(s, &mcp.Tool{
		Name:        "displacer_unfork",
		Description: "In a git worktree: stop this worktree's copy of a service and use the shared base's again.",
		Annotations: moves,
	}, handler(t, t.unfork))
	mcp.AddTool(s, &mcp.Tool{
		Name: "displacer_sync",
		Description: "In a git worktree: make the overlay run this worktree's code. Forks the services whose " +
			"build inputs or compose definitions differ from the base, plus the services that call them, and " +
			"rebuilds forks whose code changed since they were built. Nothing does this on its own: call it " +
			"when you want your edits running (displacer_status shows the pending suggestions). Services you " +
			"unforked stay with the base. Blocks until healthy.",
		Annotations: moves,
	}, handler(t, t.sync))
}

// placementSchema derives T's input schema and describes its placement: a
// node name (lowercase letters, digits, dashes), which struct tags can't
// express. It panics if the schema can't be derived, which can only be a
// programming error since the argument types are fixed.
func placementSchema[T any]() *jsonschema.Schema {
	s, err := jsonschema.For[T](nil)
	if err != nil {
		panic(err)
	}
	p := s.Properties["placement"]
	p.Pattern = "^[a-z0-9-]+$"
	p.Description = "A node name from displacer_status (`local` is this machine, `remote` the project's default server)."
	return s
}

// offlineSchema is displacer_offline's arguments, with the scopes listed.
func offlineSchema() *jsonschema.Schema {
	s, err := jsonschema.For[offlineArgs](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["scope"].Enum = []any{controller.HomeBase, controller.HomeWorktree, controller.HomeAll}
	return s
}

// handler adapts a tool body to the SDK. It bounds the call, resolves the
// project on every call (the project may start after the MCP server does,
// and the call may name another checkout of it)
// and returns the body's text as the result. The SDK turns a returned
// error into a tool error (isError), which the agent sees as the result.
func handler[In located](t tools, body func(ctx context.Context, proj string, in In) (string, error)) mcp.ToolHandlerFor[In, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		proj, err := t.cl.AwaitProject(ctx, t.project(in.directory()), overlayWait)
		if err != nil {
			return nil, nil, err
		}
		text, err := body(ctx, proj, in)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	}
}
