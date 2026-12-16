package mysql

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// login is one way to sign in to the server from inside its container.
type login struct {
	user string
	// env, for root, takes the password from the container's own
	// environment: MYSQL_ROOT_PASSWORD, MARIADB_ROOT_PASSWORD, or none.
	// It covers what the service's environment doesn't show.
	env      bool
	password string
}

// rootPassword is the root password the server service's environment sets,
// "" when it sets none (or allows an empty one).
func (a *admin) rootPassword() string {
	if p := a.s.Env("MYSQL_ROOT_PASSWORD"); p != "" {
		return p
	}
	return a.s.Env("MARIADB_ROOT_PASSWORD")
}

// candidates are the logins to try, best first: root with the service's
// password, root as the container is set up, then the app's user from the
// config.
func (a *admin) candidates() []login {
	c := []login{{user: "root", password: a.rootPassword()}, {user: "root", env: true}}
	if a.s.User != "" {
		c = append(c, login{user: a.s.User, password: a.s.Password})
	}
	return c
}

// use is the login that works, found once.
func (a *admin) use(ctx context.Context) (login, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.login != nil {
		return *a.login, nil
	}
	var errs []error
	for _, l := range a.candidates() {
		if _, err := a.run(ctx, l, "", "SELECT 1"); err != nil {
			errs = append(errs, fmt.Errorf("as %s: %w", l.user, err))
			continue
		}
		a.login = &l
		return l, nil
	}
	return login{}, errors.Join(errs...)
}

// clientPrelude finds the client tools: newer MariaDB images ship only
// mariadb and mariadb-dump. Over TCP on port $P, because the image's
// temporary server during first-run setup listens on its socket only.
const clientPrelude = `
c=$(command -v mysql || command -v mariadb) || { echo "no mysql or mariadb client in the container" >&2; exit 127; }
if [ "$3" = env ]; then MYSQL_PWD="${MYSQL_ROOT_PASSWORD:-${MARIADB_ROOT_PASSWORD:-}}"; export MYSQL_PWD; fi
`

// sqlScript runs $2 as user $1 (password source $3) in database $4, if any,
// on port $5.
const sqlScript = clientPrelude + `exec "$c" --protocol=TCP -h127.0.0.1 -P"$5" -u"$1" -N -B ${4:+"-D$4"} -e "$2"`

// run runs query as l in database db ("" for none) and returns its rows,
// tab-separated.
func (a *admin) run(ctx context.Context, l login, db, query string) (string, error) {
	return retry(ctx, func() (string, error) {
		return a.s.Exec(ctx, []string{"sh", "-c", sqlScript, "sh", l.user, query, l.mode(), db, strconv.Itoa(a.s.Port)}, l.environ()...)
	})
}

// retry repeats f while the server refuses connections, for up to half a
// minute. Some images (Bitnami's) run a throwaway server on the port while
// they set up, then restart it, so a server that answered may not for a
// moment. A refused connection ran nothing, so repeating is safe.
func retry(ctx context.Context, f func() (string, error)) (string, error) {
	deadline := time.Now().Add(30 * time.Second)
	for {
		out, err := f()
		if err == nil || !refused(err) || time.Now().After(deadline) {
			return out, err
		}
		select {
		case <-ctx.Done():
			return out, err
		case <-time.After(time.Second):
		}
	}
}

// refused reports whether err is the client failing to connect.
func refused(err error) bool {
	m := err.Error()
	return strings.Contains(m, "ERROR 2002") || strings.Contains(m, "ERROR 2003")
}

func (l login) mode() string {
	if l.env {
		return "env"
	}
	return "plain"
}

func (l login) environ() []string {
	if l.env || l.password == "" {
		return nil
	}
	return []string{"MYSQL_PWD=" + l.password}
}

// copyScript pipes a dump of database $4 into database $5 as user $1, on
// port $6.
// mysqldump runs in one transaction, so the source's writers go on. A
// dump that fails partway fails the whole thing, which a pipe alone hides.
const copyScript = clientPrelude + `
d=$(command -v mysqldump || command -v mariadb-dump) || { echo "no mysqldump or mariadb-dump in the container" >&2; exit 127; }
h=$("$d" --help 2>&1) || true
g=; case "$h" in *set-gtid-purged*) g=--set-gtid-purged=OFF;; esac
t=; case "$h" in *no-tablespaces*) t=--no-tablespaces;; esac
f=$(mktemp)
{ "$d" --protocol=TCP -h127.0.0.1 -P"$6" -u"$1" --single-transaction --routines --triggers --events --hex-blob $g $t "$4" || echo failed > "$f"; } |
	"$c" --protocol=TCP -h127.0.0.1 -P"$6" -u"$1" "$5"
rc=$?
failed=$(cat "$f"); rm -f "$f"
[ -z "$failed" ] && [ "$rc" -eq 0 ]
`

// copy fills database to with a consistent copy of database from.
func (a *admin) copy(ctx context.Context, l login, from, to string) error {
	_, err := a.s.Exec(ctx, []string{"sh", "-c", copyScript, "sh", l.user, "", l.mode(), from, to, strconv.Itoa(a.s.Port)}, l.environ()...)
	if err != nil {
		return fmt.Errorf("copy database %s to %s: %w", from, to, err)
	}
	a.s.Say(fmt.Sprintf("copied database %s into %s", from, to))
	return nil
}

// ident quotes an identifier.
func ident(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }

// lit quotes a string literal.
func lit(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `''`).Replace(s) + "'"
}
