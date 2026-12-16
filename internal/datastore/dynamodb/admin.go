package dynamodb

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"displacer.sh/displacer/internal/datastore"
)

// script is the admin run with python3 in the server's container.
//
//go:embed admin.py
var script string

// Admin runs admin.py in the server's container.
func (Engine) Admin(s datastore.Server) datastore.Admin { return admin{s: s} }

type admin struct{ s datastore.Server }

func (a admin) run(ctx context.Context, args ...string) (string, error) {
	out, err := a.s.Exec(ctx, append([]string{"python3", "-c", script}, args...),
		"DISPLACER_PORT="+strconv.Itoa(a.s.Port))
	if err != nil {
		return "", fmt.Errorf("dynamodb %s: %w", args[0], err)
	}
	return out, nil
}

// Wait polls until DynamoDB Local answers, and fails at once when it runs
// in a way worktrees can't use (-inMemory, -sharedDb).
func (a admin) Wait(ctx context.Context) error {
	for {
		out, err := a.run(ctx, "wait")
		switch {
		case err == nil && out == "ready":
			return nil
		case err == nil && strings.HasPrefix(out, "unsuitable: "):
			return fmt.Errorf("%w: %s", datastore.ErrUnsuitable, strings.TrimPrefix(out, "unsuitable: "))
		case err == nil:
			err = errors.New("DynamoDB Local is starting")
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("dynamodb not ready: %w", err)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// List is the access keys that have a database file, less those dropped.
func (a admin) List(ctx context.Context) ([]string, error) {
	out, err := a.run(ctx, "list")
	return strings.Fields(out), err
}

// Create gives key name its databases: a copy of from's in each region from
// has one, or one empty database in us-east-1 (other regions' come on
// first use). The ref is the key, name itself.
func (a admin) Create(ctx context.Context, name, from string) (datastore.Store, error) {
	st := datastore.Store{Ref: name}
	args := []string{"create", name}
	if from != "" {
		args = append(args, from)
	}
	out, err := a.run(ctx, args...)
	switch {
	case err != nil:
		return st, err
	case out == "exists":
		return st, nil
	case out == "created empty":
		a.s.Say(fmt.Sprintf("access key %s has no tables yet, so %s starts empty", from, name))
	}
	st.Created = true
	return st, nil
}

// Drop removes key name's databases, or empties those the server holds
// open and marks them dropped.
func (a admin) Drop(ctx context.Context, name string) error {
	_, err := a.run(ctx, "drop", name)
	return err
}
