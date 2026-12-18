package cli

import (
	"context"
	"log/slog"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/gitcheckout"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/tunnel"
)

// Extension is what a build adds to the displacer command: commands, the
// daemon's routes and the hub's RPCs. [Run] is the open core with none.
// [RunWith] takes one, so a build can be displacer with more in it. Every
// field is optional.
type Extension struct {
	// Commands adds commands to root. It's called once, when the root
	// command is built, after the open core's commands are in place. It may
	// add new commands under a help group ([GroupTeam], [GroupServer]), or
	// subcommands and flags on the open core's. The settings aren't loaded
	// yet when it runs: a command reads them through h once it runs.
	Commands func(h *Host, root *cobra.Command)

	// Daemon adds routes to the socket API of the daemon this binary
	// runs, with `displacer daemon` or when a command starts one. They're
	// passed to [daemon.Daemon.Extend] before it serves.
	Daemon []daemon.Extension

	// Hub adds RPCs to `displacer hub`. It's called once as the hub starts,
	// with the hub's state directory, before the hub listens. peer finds a
	// node linked to the hub by name; call it only from an RPC, once the
	// hub is serving. Hub returns the RPCs to serve, and stop, which ends
	// whatever Hub started and waits for it. The hub adds its own
	// one-time token RPC (wire.MHubNodeToken) over the map. Without Hub,
	// the hub answers wire.MRepos with [NoRepos], which older agents still
	// ask.
	Hub func(ctx context.Context, h *Host, stateDir string, peer func(name string) (*tunnel.Peer, error)) (
		rpcs map[string]mesh.RPC, stop func(), err error)

	// RepoTokens lets `displacer agent` keep checkouts of the team's repos:
	// it returns what mints the agent's tokens, given app, which opens the
	// team's own GitHub App sealed to this machine. It's called once as the
	// agent starts, and app should be called when a token is needed, since
	// an admin may seal the App later. Without RepoTokens an agent keeps no
	// checkouts.
	RepoTokens func(h *Host, app AppValues) gitcheckout.TokenSource
}

// Help groups an [Extension]'s commands can join, as headings in
// `displacer --help`.
const (
	// GroupTeam holds the commands for a team and its machines.
	GroupTeam = "Your team:"
	// GroupServer holds the commands that run on a server: the agent, the
	// hub and the like.
	GroupServer = "On a server:"
)

// ErrSilent fails a command whose output already said why. [RunWith]
// exits with status 1 and prints nothing more.
var ErrSilent = errSilent

// Host is what an [Extension]'s commands start from: the settings, the
// logger and this user's daemon. The root command loads the settings
// before any command runs, so Host's methods work inside a command's
// PreRun, RunE and the like, and not while the tree is being built.
type Host struct{ e *env }

// Config is the settings, loaded once at startup.
func (h *Host) Config() config.Config { return h.e.cfg }

// Log is the logger for operators. It writes to stderr.
func (h *Host) Log() *slog.Logger { return h.e.log }

// Daemon is a client of this user's daemon. It starts the daemon in the
// background first if it isn't running.
func (h *Host) Daemon() (*daemon.Client, error) { return h.e.ensured() }

// JoinHub joins m to the hub at hub with token, as an agent does. It
// retries until the hub answers or ctx ends. On first use it pins the
// hub's certificate in hub.json in stateDir, and later joins expect that
// certificate.
func (h *Host) JoinHub(ctx context.Context, m *mesh.Mesh, stateDir, hub, token string) {
	joinHub(ctx, h.e, m, agentOpts{stateDir: stateDir, hub: hub, hubToken: token})
}

// DefaultString sets *v to def unless cmd's flag was given. It's how a
// flag defaults from a setting: settings load after flags are declared,
// so call it from the command's PreRun.
func DefaultString(cmd *cobra.Command, flag string, v *string, def string) {
	defaultString(cmd, flag, v, def)
}

// Confirm asks question on the terminal and reads a line from stdin. Only
// y or yes is yes.
func Confirm(question string) bool { return confirm(question) }

// OrDash is s, or "-" when it's empty, for a table's cell.
func OrDash(s string) string { return orDash(s) }

// Table is a table printed to stdout in aligned columns, as the open
// core's commands print theirs. Make one with [NewTable].
type Table struct{ t *table }

// NewTable starts a table with header as its first row. With no header,
// that first row is an empty line.
func NewTable(header ...any) Table { return Table{newTable(header...)} }

// Row adds a row. Each column is formatted with fmt.Sprint.
func (t Table) Row(cols ...any) { t.t.row(cols...) }

// Flush prints the table. It returns the first error writing it hit.
func (t Table) Flush() error { return t.t.flush() }
