package clickhouse

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"displacer.sh/displacer/internal/datastore"
)

// Admin runs clickhouse-client in the server's container.
func (Engine) Admin(s datastore.Server) datastore.Admin { return admin{s: s} }

type admin struct{ s datastore.Server }

// dataEngines are the table engines a copy fills: they hold their own data
// and nothing outside the server.
var dataEngines = regexp.MustCompile(`^(Replacing|Summing|Aggregating|Collapsing|VersionedCollapsing|Graphite)?MergeTree$|^(Log|TinyLog|StripeLog|Memory)$`)

// uuidClause is the "UUID '...'" a stored definition may carry, which a
// copy must not reuse.
var uuidClause = regexp.MustCompile(`(?i)\s+UUID\s+'[0-9a-f-]+'`)

// run is clickhouse-client with query, and params as {name:Type} values.
func (a admin) run(ctx context.Context, host, query string, params ...string) (string, error) {
	cmd := []string{"clickhouse-client"}
	if host != "" {
		cmd = append(cmd, "--host", host)
	}
	for i := 0; i+1 < len(params); i += 2 {
		cmd = append(cmd, "--param_"+params[i]+"="+params[i+1])
	}
	cmd = append(cmd, "--query", query)
	var env []string
	if a.s.User != "" {
		env = append(env, "CLICKHOUSE_USER="+a.s.User)
	}
	if a.s.Password != "" {
		env = append(env, "CLICKHOUSE_PASSWORD="+a.s.Password)
	}
	return a.s.Exec(ctx, cmd, env...)
}

// Wait returns once the server answers on the container's own address. The
// image's first server, which creates CLICKHOUSE_DB and the user, listens
// on loopback only and then stops, so answering on the hostname means the
// real one is up.
func (a admin) Wait(ctx context.Context) error {
	for {
		host, err := a.s.Exec(ctx, []string{"hostname"})
		if err == nil {
			_, err = a.run(ctx, host, "SELECT 1")
		}
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("clickhouse not ready: %w", err)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// List is the databases a worktree could have: not the system ones, and
// "default" only when it is the base.
func (a admin) List(ctx context.Context) ([]string, error) {
	out, err := a.run(ctx, "", "SELECT name FROM system.databases ORDER BY name")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, n := range strings.Split(out, "\n") {
		if n = strings.TrimSpace(n); n != "" && !system(n) && (n != "default" || a.s.Name == "default") {
			names = append(names, n)
		}
	}
	return names, nil
}

func (a admin) exists(ctx context.Context, name string) (bool, error) {
	out, err := a.run(ctx, "", "SELECT count() FROM system.databases WHERE name = {n:String}", "n", name)
	return out == "1", err
}

// Create makes database name, copying from's tables and views when from
// isn't "". A copy that fails is dropped again.
func (a admin) Create(ctx context.Context, name, from string) (datastore.Store, error) {
	st := datastore.Store{Ref: name}
	if system(name) || name == "default" {
		return st, fmt.Errorf("clickhouse: %q is the server's own database", name)
	}
	if ok, err := a.exists(ctx, name); err != nil || ok {
		return st, err
	}
	if from != "" {
		if ok, err := a.exists(ctx, from); err != nil || !ok {
			return st, errors.Join(err, fmt.Errorf("clickhouse: no database %q to copy", from))
		}
	}
	if _, err := a.run(ctx, "", "CREATE DATABASE IF NOT EXISTS "+quote(name)); err != nil {
		return st, err
	}
	if from == "" {
		st.Created = true
		return st, nil
	}
	if err := a.copyDB(ctx, from, name); err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		return st, errors.Join(fmt.Errorf("copying %s to %s: %w", from, name, err), a.Drop(cleanup, name))
	}
	st.Created = true
	return st, nil
}

// Drop removes database name and waits until its data is gone.
func (a admin) Drop(ctx context.Context, name string) error {
	if system(name) {
		return fmt.Errorf("clickhouse: %q is the server's own database", name)
	}
	_, err := a.run(ctx, "", "DROP DATABASE IF EXISTS "+quote(name)+" SYNC")
	return err
}

type table struct{ name, engine string }

func (a admin) tables(ctx context.Context, db string) ([]table, error) {
	out, err := a.run(ctx, "", "SELECT name, engine FROM system.tables WHERE database = {db:String} ORDER BY name", "db", db)
	if err != nil {
		return nil, err
	}
	var ts []table
	for _, l := range strings.Split(out, "\n") {
		if n, e, ok := strings.Cut(l, "\t"); ok && !strings.HasPrefix(n, ".inner") {
			ts = append(ts, table{n, e})
		}
	}
	return ts, nil
}

// copyDB copies from's tables, then its views, into the empty database to.
func (a admin) copyDB(ctx context.Context, from, to string) error {
	ts, err := a.tables(ctx, from)
	if err != nil {
		return err
	}
	var views []table
	for _, t := range ts {
		switch {
		case dataEngines.MatchString(t.engine):
			if err := a.copyTable(ctx, from, to, t.name); err != nil {
				return err
			}
		case t.engine == "View" || t.engine == "MaterializedView":
			views = append(views, t)
		default:
			a.s.Say(fmt.Sprintf("%s.%s (%s) is not copied to %s", from, t.name, t.engine, to))
		}
	}
	return a.copyViews(ctx, from, to, views)
}

func (a admin) copyTable(ctx context.Context, from, to, name string) error {
	src, dst := quote(from)+"."+quote(name), quote(to)+"."+quote(name)
	if _, err := a.run(ctx, "", "CREATE TABLE "+dst+" AS "+src); err != nil {
		return err
	}
	_, err := a.run(ctx, "", "INSERT INTO "+dst+" SELECT * FROM "+src)
	return err
}

// copyViews makes views from their definitions. A view may read another,
// so it retries what failed until a round makes no progress.
func (a admin) copyViews(ctx context.Context, from, to string, views []table) error {
	for len(views) > 0 {
		var failed []table
		var last error
		for _, v := range views {
			if err := a.copyView(ctx, from, to, v.name); err != nil {
				failed, last = append(failed, v), fmt.Errorf("view %s: %w", v.name, err)
			}
		}
		if len(failed) == len(views) {
			return last
		}
		views = failed
	}
	return nil
}

func (a admin) copyView(ctx context.Context, from, to, name string) error {
	ddl, err := a.run(ctx, "", "SELECT create_table_query FROM system.tables WHERE database = {db:String} AND name = {t:String} FORMAT TSVRaw", "db", from, "t", name)
	if err != nil {
		return err
	}
	_, err = a.run(ctx, "", rewriteDB(uuidClause.ReplaceAllString(ddl, ""), from, to))
	return err
}
