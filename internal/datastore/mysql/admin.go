package mysql

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"displacer.sh/displacer/internal/datastore"
)

// admin is the Admin for one server. It finds out once which login works.
type admin struct {
	s datastore.Server

	mu    sync.Mutex
	login *login
}

// Wait returns once the server takes commands over TCP with networking on,
// and no setup server is running, or ctx ends. The official images' throwaway
// server runs with --skip-networking, so a TCP connection that works is the
// real one's. Bitnami's listens on 127.0.0.1 (--bind-address=127.0.0.1) and
// then restarts as the real one, so settled looks for it in the container's
// processes.
func (a *admin) Wait(ctx context.Context) error {
	var last error
	for {
		l, err := a.use(ctx)
		if err == nil {
			var out string
			out, err = a.run(ctx, l, "", "SELECT @@skip_networking")
			if err == nil && out == "0" {
				err = a.settled(ctx)
				if err == nil {
					return nil
				}
			} else if err == nil {
				err = fmt.Errorf("networking is off: %q", out)
			}
			// The login may be a setup server's: find it again.
			a.mu.Lock()
			a.login = nil
			a.mu.Unlock()
		}
		last = err
		select {
		case <-ctx.Done():
			return fmt.Errorf("mysql server not ready: %w (last: %v)", ctx.Err(), last)
		case <-time.After(time.Second):
		}
	}
}

// setupScript prints "setup" when the container runs a server that is not its
// main process and was started the way the images start their throwaway one.
// The script's own argv[0] is sh, so it can't match itself.
const setupScript = `
for d in /proc/[0-9]*; do
  [ "${d#/proc/}" = 1 ] && continue
  c=$(tr '\0' '\n' < "$d/cmdline" 2>/dev/null) || continue
  case "$(printf %s "$c" | head -n 1)" in
    *mysqld|*mariadbd)
      case "
$c
" in
        *"
--skip-networking
"*|*"
--bind-address=127.0.0.1
"*) echo setup; exit 0;;
      esac;;
  esac
done
`

// settled is an error while an image's setup server runs.
func (a *admin) settled(ctx context.Context) error {
	out, err := a.s.Exec(ctx, []string{"sh", "-c", setupScript})
	if err != nil {
		return err
	}
	if out != "" {
		return errors.New("the image is still setting up its server")
	}
	return nil
}

// List is every database but the server's own.
func (a *admin) List(ctx context.Context) ([]string, error) {
	l, err := a.use(ctx)
	if err != nil {
		return nil, err
	}
	out, err := a.run(ctx, l, "", "SELECT schema_name FROM information_schema.schemata ORDER BY 1")
	var names []string
	for _, n := range strings.Fields(out) {
		if !system[strings.ToLower(n)] {
			names = append(names, n)
		}
	}
	return names, err
}

// Create makes database name with the character set of from (or of the
// base, for an empty one), grants the app's user rights on it, and fills it
// from a consistent dump of from.
func (a *admin) Create(ctx context.Context, name, from string) (datastore.Store, error) {
	st := datastore.Store{Ref: name}
	l, err := a.use(ctx)
	if err != nil {
		return st, err
	}
	if exists, err := a.exists(ctx, l, name); err != nil || exists {
		return st, err
	}
	if err := a.makeDB(ctx, l, name, from); err != nil {
		return st, err
	}
	if from != "" {
		if err := a.copy(ctx, l, from, name); err != nil {
			return st, errors.Join(err, a.Drop(ctx, name))
		}
	}
	st.Created = true
	return st, nil
}

// Drop ends sessions using database name and drops it.
func (a *admin) Drop(ctx context.Context, name string) error {
	l, err := a.use(ctx)
	if err != nil {
		return err
	}
	// Best effort: ending sessions needs rights a plain user lacks.
	if ids, err := a.run(ctx, l, "", "SELECT id FROM information_schema.processlist WHERE db = "+lit(name)+" AND id <> CONNECTION_ID()"); err == nil {
		for _, id := range strings.Fields(ids) {
			_, _ = a.run(ctx, l, "", "KILL "+id)
		}
	}
	_, err = a.run(ctx, l, "", "DROP DATABASE IF EXISTS "+ident(name))
	return err
}

func (a *admin) exists(ctx context.Context, l login, name string) (bool, error) {
	out, err := a.run(ctx, l, "", "SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name = "+lit(name))
	return out != "" && out != "0", err
}

// makeDB creates database name with the character set and collation of
// like, or of the base database, when it has one.
func (a *admin) makeDB(ctx context.Context, l login, name, like string) error {
	if like == "" {
		like = a.s.Name
	}
	q := "CREATE DATABASE IF NOT EXISTS " + ident(name)
	out, err := a.run(ctx, l, "", "SELECT default_character_set_name, default_collation_name FROM information_schema.schemata WHERE schema_name = "+lit(like))
	if f := strings.Fields(out); err == nil && len(f) == 2 {
		q += " CHARACTER SET " + f[0] + " COLLATE " + f[1]
	}
	if _, err := a.run(ctx, l, "", q); err != nil {
		if strings.Contains(err.Error(), "denied") {
			err = fmt.Errorf("%w: creating databases needs root: set the root password on the service, or grant %q the right to create them", err, l.user)
		}
		return err
	}
	return a.grant(ctx, l, name)
}

// grant gives the app's user all rights on database name, for every host it
// is defined for. Without it the user could not open the new database. It
// does nothing when the admin is the app's user already.
func (a *admin) grant(ctx context.Context, l login, name string) error {
	u := a.s.User
	if u == "" || u == "root" || u == l.user {
		return nil
	}
	hosts, err := a.run(ctx, l, "", "SELECT host FROM mysql.user WHERE user = "+lit(u))
	if err != nil {
		return fmt.Errorf("find %s's hosts: %w", u, err)
	}
	for _, h := range strings.Fields(hosts) {
		q := "GRANT ALL PRIVILEGES ON " + ident(name) + ".* TO " + lit(u) + "@" + lit(h)
		if _, err := a.run(ctx, l, "", q); err != nil {
			return fmt.Errorf("grant %s on %s: %w", u, name, err)
		}
	}
	return nil
}
