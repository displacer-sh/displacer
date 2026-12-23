package pgadmin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// MaxIdent is Postgres's identifier limit in bytes (NAMEDATALEN - 1).
const MaxIdent = 63

// Exec runs cmd in the server's container with env added, and returns its
// trimmed stdout. A non-zero exit is an error carrying stderr.
type Exec func(ctx context.Context, cmd []string, env ...string) (string, error)

// Server is one Postgres server, administered as User.
type Server struct {
	// Exec runs a command in the server's container.
	Exec     Exec
	User     string
	Password string
	// Host, when set, is where the tools connect (PGHOST) instead of the
	// container's socket. 127.0.0.1 reaches only the real server, never
	// the socket-only server the postgres image runs during first-run
	// setup.
	Host string
	// Stream runs a command like Exec but feeds it stdin and copies its
	// stdout as it runs, for dumps and restores. When it's nil, they fail.
	Stream Stream
}

// Stream runs cmd in the server's container with env added, stdin (when
// not nil) as its input and stdout as its output. A non-zero exit is an
// error.
type Stream func(ctx context.Context, cmd []string, env []string, stdin io.Reader, stdout io.Writer) error

// env is what every command gets: the password, and the host if set.
func (s Server) env(more ...string) []string {
	env := []string{"PGPASSWORD=" + s.Password}
	if s.Host != "" {
		env = append(env, "PGHOST="+s.Host)
	}
	return append(env, more...)
}

// Name fits n to Postgres's identifier limit, keeping it unique by
// replacing the tail with a hash of the whole name.
func Name(n string) string {
	if len(n) <= MaxIdent {
		return n
	}
	sum := sha256.Sum256([]byte(n))
	h := hex.EncodeToString(sum[:])[:8]
	return n[:MaxIdent-len(h)-1] + "_" + h
}

// Safe lowercases s and turns anything but letters, digits and
// underscores into underscores.
func Safe(s string) string {
	b := []byte(strings.ToLower(s))
	for i, c := range b {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			b[i] = '_'
		}
	}
	return string(b)
}

// OverlayName is a worktree's database beside base: "<base>__<instance>",
// made safe and cut to 63 bytes with a hash suffix when longer.
func OverlayName(base, instance string) string {
	return Name(base + "__" + Safe(instance))
}

// TemplateName is the snapshot of base that copies are made from.
func TemplateName(base string) string { return Name(base + "_template") }

// Ident quotes a Postgres identifier.
func Ident(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// Literal quotes a Postgres string literal.
func Literal(s string) string { return `'` + strings.ReplaceAll(s, `'`, `''`) + `'` }

// Psql runs each statement on its own (CREATE and DROP DATABASE can't run
// in a transaction) against the postgres database and returns the trimmed,
// unaligned output.
func (s Server) Psql(ctx context.Context, sql ...string) (string, error) {
	return s.PsqlIn(ctx, "postgres", sql...)
}

// PsqlIn is Psql against database db.
func (s Server) PsqlIn(ctx context.Context, db string, sql ...string) (string, error) {
	cmd := []string{"psql", "-X", "-q", "-t", "-A", "-v", "ON_ERROR_STOP=1", "-U", s.User, "-d", db}
	for _, q := range sql {
		cmd = append(cmd, "-c", q)
	}
	return s.Exec(ctx, cmd, s.env()...)
}

// Exists reports whether database name exists.
func (s Server) Exists(ctx context.Context, name string) (bool, error) {
	out, err := s.Psql(ctx, "SELECT 1 FROM pg_database WHERE datname = "+Literal(name))
	return out == "1", err
}

// Databases lists the server's database names.
func (s Server) Databases(ctx context.Context) ([]string, error) {
	out, err := s.Psql(ctx, "SELECT datname FROM pg_database ORDER BY datname")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// CreateSQL is CREATE DATABASE name owned by owner, copied from template
// when it isn't "", with Postgres's file copy from version 15 (a clone on
// 18 with file_copy_method = clone).
func CreateSQL(name, owner, template string, version int) string {
	q := fmt.Sprintf("CREATE DATABASE %s OWNER %s", Ident(name), Ident(owner))
	if template != "" {
		q += " TEMPLATE " + Ident(template)
		if version >= 150000 {
			q += " STRATEGY FILE_COPY"
		}
	}
	return q
}

// Create makes database name owned by owner, from template if it isn't "".
// Postgres refuses to copy a database anyone is connected to, and
// monitoring tools connect to every database, so a snapshot displacer made
// is closed to connections while it's copied. Another template, such as
// one a team fills by hand, is left alone.
func (s Server) Create(ctx context.Context, name, owner, template string) error {
	v := 0
	if template != "" {
		out, err := s.Psql(ctx, "SHOW server_version_num")
		if err != nil {
			return err
		}
		v, _ = strconv.Atoi(out)
		_, ours, err := s.snapshotTime(ctx, template)
		if err != nil {
			return err
		}
		if ours {
			// Reopened even if ctx ends. Left closed, it would still be
			// copied and refreshed, so failing to reopen it isn't an error.
			defer func() { _, _ = s.Psql(context.WithoutCancel(ctx), allowConnections(template, true)) }()
			if _, err := s.Psql(ctx, allowConnections(template, false), endSessions(template)); err != nil {
				return fmt.Errorf("close %s to copy it: %w", template, err)
			}
		}
	}
	_, err := s.Psql(ctx, CreateSQL(name, owner, template, v))
	return err
}

// allowConnections is the SQL that opens or closes database db.
func allowConnections(db string, allow bool) string {
	return fmt.Sprintf("ALTER DATABASE %s WITH ALLOW_CONNECTIONS %t", Ident(db), allow)
}

// endSessions is the SQL that ends every other session on database db.
func endSessions(db string) string {
	return fmt.Sprintf("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = %s AND pid <> pg_backend_pid()", Literal(db))
}

// Drop drops database name if it exists, disconnecting its sessions.
func (s Server) Drop(ctx context.Context, name string) error {
	_, err := s.Psql(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", Ident(name)))
	return err
}

// templateComment marks a template displacer made, with when.
const templateComment = "displacer snapshot of %s at %d"

// snapshotTime is when displacer made db as a snapshot, and whether it did.
func (s Server) snapshotTime(ctx context.Context, db string) (time.Time, bool, error) {
	comment, err := s.Psql(ctx, "SELECT coalesce(shobj_description(oid, 'pg_database'), '') FROM pg_database WHERE datname = "+Literal(db))
	if err != nil {
		return time.Time{}, false, err
	}
	var at int64
	if _, err := fmt.Sscanf(comment, templateComment, new(string), &at); err != nil {
		return time.Time{}, false, nil // no comment, or someone else's
	}
	return time.Unix(at, 0), true, nil
}

// Snapshot makes src's template (TemplateName) no older than maxAge and
// returns its name, and whether it had to refresh it. Postgres can't copy a
// database that has open connections, and an app always is connected, so
// copies come from the template: a pg_dump/pg_restore of src, which reads
// a consistent view and disconnects nobody. The template is owned by owner.
// Callers serialize snapshots of one source.
func (s Server) Snapshot(ctx context.Context, src, owner string, maxAge time.Duration) (string, bool, error) {
	return s.snapshot(ctx, src, TemplateName(src), owner, "", maxAge)
}

// SnapshotAs is Snapshot into tmpl with everything in it owned by role:
// restored with --no-owner --no-acl as that role. A team base's database
// belongs to its server's superuser, so a member's copies of it come from
// a template of their own like this one, or their role couldn't use them.
func (s Server) SnapshotAs(ctx context.Context, src, tmpl, role string, maxAge time.Duration) (string, bool, error) {
	return s.snapshot(ctx, src, tmpl, role, role, maxAge)
}

// snapshot refreshes tmpl from src unless its comment says it's younger
// than maxAge. It recreates tmpl owned by owner and restores into it, as
// role as when that isn't empty. The dump goes to a file in the container
// rather than a pipe, so a failing pg_dump can't pass for an empty one.
func (s Server) snapshot(ctx context.Context, src, tmpl, owner, as string, maxAge time.Duration) (string, bool, error) {
	at, ok, err := s.snapshotTime(ctx, tmpl)
	if err != nil {
		return "", false, err
	}
	if ok && time.Since(at) < maxAge {
		return tmpl, false, nil
	}
	if _, err := s.Psql(ctx,
		fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", Ident(tmpl)),
		fmt.Sprintf("CREATE DATABASE %s OWNER %s", Ident(tmpl), Ident(owner))); err != nil {
		return "", false, err
	}
	restore := `pg_restore -U "$SW_USER" --exit-on-error -d "$SW_DST" "$f"`
	if as != "" {
		restore = `pg_restore -U "$SW_USER" --exit-on-error --no-owner --no-acl --role="$SW_ROLE" -d "$SW_DST" "$f"`
	}
	script := `f=$(mktemp) && pg_dump -U "$SW_USER" -Fc -f "$f" "$SW_SRC" && ` + restore + `; rc=$?; rm -f "$f"; exit $rc`
	if _, err := s.Exec(ctx, []string{"sh", "-c", script},
		s.env("SW_USER="+s.User, "SW_SRC="+src, "SW_DST="+tmpl, "SW_ROLE="+as)...); err != nil {
		return "", false, fmt.Errorf("snapshot %s: %w", src, err)
	}
	stamp := fmt.Sprintf(templateComment, src, time.Now().Unix())
	if _, err := s.Psql(ctx, fmt.Sprintf("COMMENT ON DATABASE %s IS %s", Ident(tmpl), Literal(stamp))); err != nil {
		return "", false, err
	}
	return tmpl, true, nil
}
