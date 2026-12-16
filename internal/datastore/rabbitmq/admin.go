package rabbitmq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"displacer.sh/displacer/internal/datastore"
)

// readyTag marks a vhost Create has finished.
const readyTag = "displacer"

// admin runs rabbitmqctl in the node's container.
type admin struct{ s datastore.Server }

// ctl runs rabbitmqctl quietly with args.
func (a admin) ctl(ctx context.Context, args ...string) (string, error) {
	return a.s.Exec(ctx, append([]string{"rabbitmqctl", "-q"}, args...))
}

// Wait polls until the node has booted and is the container's own
// server, not one a setup script started.
func (a admin) Wait(ctx context.Context) error {
	for {
		err := a.ready(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for rabbitmq: %w (last: %v)", ctx.Err(), err)
		case <-time.After(time.Second):
		}
	}
}

// ready reports whether the node has finished booting and runs as the
// container's server: no process between it and the container's first
// is a shell running an entrypoint or setup script. bitnami's setup
// starts the node from its setup script to make the user and vhost,
// stops it and starts it again; the official image starts it once.
func (a admin) ready(ctx context.Context) error {
	if _, err := a.ctl(ctx, "await_startup", "--timeout", "10"); err != nil {
		return err
	}
	if _, err := a.s.Exec(ctx, []string{"rabbitmq-diagnostics", "-q", "check_running"}); err != nil {
		return err
	}
	pid, err := a.ctl(ctx, "eval", "os:getpid().")
	if err != nil {
		return err
	}
	chain, err := a.s.Exec(ctx, []string{"sh", "-c", ancestors, "sh", strings.Trim(pid, `"`)})
	if err != nil {
		return err
	}
	for _, line := range strings.Split(chain, "\n") {
		if strings.Contains(line, "entrypoint") || strings.Contains(line, "setup") {
			return fmt.Errorf("the node is a setup server, started by %q", strings.TrimSpace(line))
		}
	}
	return nil
}

// ancestors prints the command line of each ancestor of process $1, up to
// and including the container's first.
const ancestors = `p=$1
while [ "$p" -gt 1 ]; do
	read -r _ _ _ p _ < "/proc/$p/stat" || exit 1
	tr '\0' ' ' < "/proc/$p/cmdline"; echo
done`

// vhostInfo is a row of list_vhosts.
type vhostInfo struct {
	Name             string   `json:"name"`
	Tags             []string `json:"tags"`
	DefaultQueueType string   `json:"default_queue_type"`
}

func (a admin) vhosts(ctx context.Context) ([]vhostInfo, error) {
	out, err := a.ctl(ctx, "list_vhosts", "name", "tags", "default_queue_type", "--formatter", "json")
	if err != nil {
		return nil, err
	}
	var vs []vhostInfo
	if err := json.Unmarshal([]byte(out), &vs); err != nil {
		return nil, fmt.Errorf("list_vhosts: %w", err)
	}
	return vs, nil
}

// find is the vhost called name among vs.
func find(vs []vhostInfo, name string) (vhostInfo, bool) {
	i := slices.IndexFunc(vs, func(v vhostInfo) bool { return v.Name == name })
	if i < 0 {
		return vhostInfo{}, false
	}
	return vs[i], true
}

// List is every vhost on the node: RabbitMQ has none of its own but "/",
// which may be the base.
func (a admin) List(ctx context.Context) ([]string, error) {
	vs, err := a.vhosts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.Name)
	}
	return out, nil
}

// Create makes vhost name with the base's layout and permissions, and
// tags it done. A vhost that exists untagged was left half made, and is
// finished.
func (a admin) Create(ctx context.Context, name, from string) (datastore.Store, error) {
	st := datastore.Store{Ref: name}
	if from != "" {
		return st, errors.New("rabbitmq can't copy a vhost's messages: start it fresh")
	}
	vs, err := a.vhosts(ctx)
	if err != nil {
		return st, err
	}
	v, exists := find(vs, name)
	if exists && slices.Contains(v.Tags, readyTag) {
		return st, nil
	}
	base, hasBase := find(vs, a.s.Name)
	if !exists {
		args := []string{"add_vhost", name, "--description", "displacer: a worktree's " + a.s.Name}
		if t := base.DefaultQueueType; slices.Contains([]string{"classic", "quorum", "stream"}, t) {
			args = append(args, "--default-queue-type", t)
		}
		if _, err := a.ctl(ctx, args...); err != nil {
			return st, err
		}
	}
	var users []string
	if hasBase {
		if users, err = a.copyLayout(ctx, a.s.Name, name); err != nil {
			return st, err
		}
	}
	if err := a.grantUser(ctx, name, users); err != nil {
		return st, err
	}
	if _, err := a.ctl(ctx, "update_vhost_metadata", name, "--tags", readyTag); err != nil {
		return st, err
	}
	st.Created = true
	return st, nil
}

// grantUser gives the server's user full permissions on vhost unless it
// is among users, who have the base's. A user that doesn't exist is only
// a note when others have permissions there.
func (a admin) grantUser(ctx context.Context, vhost string, users []string) error {
	if a.s.User == "" || slices.Contains(users, a.s.User) {
		return nil
	}
	_, err := a.ctl(ctx, "set_permissions", "-p", vhost, a.s.User, ".*", ".*", ".*")
	if err != nil && len(users) > 0 && strings.Contains(err.Error(), "does not exist") {
		a.s.Say(fmt.Sprintf("rabbitmq has no user %s to give vhost %s to", a.s.User, vhost))
		return nil
	}
	return err
}

// Drop deletes vhost name, closing its connections.
func (a admin) Drop(ctx context.Context, name string) error {
	vs, err := a.vhosts(ctx)
	if err != nil {
		return err
	}
	if _, ok := find(vs, name); !ok {
		return nil
	}
	_, err = a.ctl(ctx, "delete_vhost", name)
	if err != nil && strings.Contains(err.Error(), "does not exist") {
		return nil
	}
	return err
}
