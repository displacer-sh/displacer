package cli

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/pairing"
)

// env is what every command starts from: the loaded settings, the logger,
// and the store of the joined hub and this node's name. The root command
// fills it in before any command runs.
type env struct {
	cfg     config.Config
	envFile string // the file named with --env-file or DISPLACER_ENV_FILE, if any
	log     *slog.Logger
	pairs   pairing.Store
	ext     Extension // what the build adds (RunWith)
}

// bootstrap loads the settings (the process environment over the env file
// over the defaults) and builds the logger. It keeps the env file's path
// only when one was named, so a daemon a command starts reads the same
// file.
func (e *env) bootstrap(envFileFlag string) error {
	environ, err := config.Environ(envFileFlag)
	if err != nil {
		return err
	}
	cfg, err := config.Load(environ)
	if err != nil {
		return fmt.Errorf("configuration:\n%w", err)
	}
	e.cfg, e.log, e.pairs = cfg, newLogger(cfg), pairing.NewStore(cfg.Dir)
	if file, explicit := config.EnvFile(envFileFlag, os.Getenv); explicit {
		e.envFile = file
	}
	return nil
}

// newLogger is the operators' logger on stderr, as text or JSON.
func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.Log.Level}
	if cfg.Log.Format == "json" {
		return slog.New(slog.NewJSONHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, opts))
}

// signalContext is cancelled by Ctrl-C or SIGTERM.
func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// client talks to this user's daemon.
func (e *env) client() *daemon.Client { return daemon.NewClient(e.cfg.SocketPath()) }

// runningClient is client, or ErrNotRunning when no daemon answers.
func (e *env) runningClient() (*daemon.Client, error) {
	cl := e.client()
	if !cl.Running() {
		return nil, daemon.ErrNotRunning
	}
	return cl, nil
}

// runningNodeName is the node name the running daemon uses, so a command
// run from a shell with other settings doesn't register this machine under
// a second name; with no daemon running it's nodeName.
func (e *env) runningNodeName(ctx context.Context) string {
	if cl, err := e.runningClient(); err == nil {
		if in, err := cl.Info(ctx); err == nil && in.Node != "" {
			return in.Node
		}
	}
	return e.nodeName()
}

// nodeName is this machine's node name: DISPLACER_NODE, else the name saved
// when joining, else one from the hostname.
func (e *env) nodeName() string {
	if e.cfg.Daemon.Node != "" {
		return e.cfg.Daemon.Node
	}
	if n := e.pairs.NodeName(); n != "" {
		return n
	}
	return config.DefaultNodeName()
}
