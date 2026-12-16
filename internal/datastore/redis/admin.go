package redis

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"displacer.sh/displacer/internal/datastore"
)

// Admin runs the server's CLI in its container.
func (e Engine) Admin(s datastore.Server) datastore.Admin { return &admin{e: e, s: s} }

type admin struct {
	e   Engine
	s   datastore.Server
	cli string // the tool that answered, once Wait found it
}

// run is one command with the CLI that answered.
func (a *admin) run(ctx context.Context, args ...string) (string, error) {
	if a.cli == "" {
		if err := a.find(ctx); err != nil {
			return "", err
		}
	}
	return a.exec(ctx, a.cli, args...)
}

// exec runs one command with CLI cli.
func (a *admin) exec(ctx context.Context, cli string, args ...string) (string, error) {
	p := a.s.Port
	if p == 0 {
		p = port
	}
	cmd := []string{cli, "-e", "-p", strconv.Itoa(p)}
	if a.s.User != "" {
		cmd = append(cmd, "--user", a.s.User)
	}
	var env []string
	if a.s.Password != "" {
		env = []string{"REDISCLI_AUTH=" + a.s.Password}
	}
	return a.s.Exec(ctx, append(cmd, args...), env...)
}

// eval runs a Lua script with Marker as its one key.
func (a *admin) eval(ctx context.Context, script string, args ...string) (string, error) {
	return a.run(ctx, append([]string{"EVAL", script, "1", Marker}, args...)...)
}

// find picks the first CLI of the flavor's that gets PONG.
func (a *admin) find(ctx context.Context) error {
	var errs []error
	for _, c := range a.e.f.cli {
		out, err := a.exec(ctx, c, "PING")
		if err == nil && out == "PONG" {
			a.cli = c
			return nil
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Wait returns once a CLI gets PONG, and refuses a server with one database.
func (a *admin) Wait(ctx context.Context) error {
	var last error
	for {
		if last = a.find(ctx); last == nil {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s not ready: %w", a.e.f.title, errors.Join(ctx.Err(), last))
		case <-time.After(300 * time.Millisecond):
		}
	}
	if n := a.databases(ctx); n == 1 {
		return fmt.Errorf("%w: %s has one database; set databases to 16 or more in its config", datastore.ErrUnsuitable, a.e.f.title)
	}
	return nil
}

// databases is the server's databases setting, or 0 when CONFIG GET isn't
// allowed.
func (a *admin) databases(ctx context.Context) int {
	out, err := a.run(ctx, "CONFIG", "GET", "databases")
	if f := strings.Fields(out); err == nil && len(f) == 2 {
		if n, err := strconv.Atoi(f[1]); err == nil {
			return n
		}
	}
	return 0
}

// db is one numbered database as scan finds it.
type db struct {
	n    int
	size int64
	mark string
}

// scan is every database: how many keys it holds and its marker. With n 0
// it selects databases until one is out of range, up to 1024.
const scanScript = `
local n = tonumber(ARGV[1])
if n == 0 then n = 1024 end
local out = {}
for i = 0, n - 1 do
  local r = redis.pcall('SELECT', i)
  if type(r) == 'table' and r.err then break end
  local m = redis.pcall('GET', KEYS[1])
  if type(m) ~= 'string' then m = '' end
  out[#out + 1] = {i, redis.call('DBSIZE'), m}
end
return cjson.encode(out)`

func (a *admin) scan(ctx context.Context) ([]db, error) {
	out, err := a.eval(ctx, scanScript, strconv.Itoa(a.databases(ctx)))
	if err != nil {
		return nil, err
	}
	var rows [][3]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		return nil, fmt.Errorf("databases: %w: %q", err, out)
	}
	dbs := make([]db, 0, len(rows))
	for _, r := range rows {
		n, _ := r[0].(float64)
		size, _ := r[1].(float64)
		mark, _ := r[2].(string)
		dbs = append(dbs, db{n: int(n), size: int64(size), mark: mark})
	}
	return dbs, nil
}

// Pending is the prefix of a marker on a database whose copy hasn't
// finished: "pending:0__feat_x".
const Pending = "pending:"

// lookup is the first database whose marker is mark.
func lookup(dbs []db, mark string) (db, bool) {
	for _, d := range dbs {
		if d.mark == mark {
			return d, true
		}
	}
	return db{}, false
}

// List is the base and every finished store a marker names. A store whose
// copy never finished is left out: it isn't a store yet.
func (a *admin) List(ctx context.Context) ([]string, error) {
	dbs, err := a.scan(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{a.s.Name}
	for _, d := range dbs {
		// A half-made copy is listed by its name, so prune drops one
		// whose worktree has gone; Create redoes it for one that hasn't.
		m := strings.TrimPrefix(d.mark, Pending)
		if m != "" && m != a.s.Name && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	slices.Sort(out)
	return out, nil
}

// claimScript marks database ARGV[1] with ARGV[2] if it is empty.
const claimScript = `
redis.call('SELECT', ARGV[1])
if redis.call('DBSIZE') ~= 0 then return 0 end
redis.call('SET', KEYS[1], ARGV[2])
return 1`

// Create returns the database marked name, or claims one: the database
// whose copy for name was interrupted, emptied again, else a free one
// (empty, unmarked and not the base's or from's). A copy claims it with a
// Pending marker, copies from's keys, and only then marks it name; if the
// copy fails the database is emptied again.
func (a *admin) Create(ctx context.Context, name, from string) (datastore.Store, error) {
	if from != "" && !isNumber(from) {
		return datastore.Store{}, fmt.Errorf("can't copy %q: not a database number", from)
	}
	dbs, err := a.scan(ctx)
	if err != nil {
		return datastore.Store{}, err
	}
	if d, ok := lookup(dbs, name); ok {
		return datastore.Store{Ref: strconv.Itoa(d.n)}, nil
	}
	cands := a.free(dbs, name, from)
	if d, ok := lookup(dbs, Pending+name); ok {
		if _, err := a.run(ctx, "-n", strconv.Itoa(d.n), "FLUSHDB", "ASYNC"); err != nil {
			return datastore.Store{}, err
		}
		cands = append([]int{d.n}, cands...)
	}
	mark := name
	if from != "" {
		mark = Pending + name
	}
	for _, n := range cands {
		ok, err := a.eval(ctx, claimScript, strconv.Itoa(n), mark)
		if err != nil {
			return datastore.Store{}, err
		}
		if ok != "1" {
			continue
		}
		st := datastore.Store{Ref: strconv.Itoa(n), Created: true}
		if from == "" {
			return st, nil
		}
		if err := a.copy(ctx, from, n); err != nil {
			return datastore.Store{}, errors.Join(fmt.Errorf("copy database %s into %d: %w", from, n, err), a.Drop(ctx, name))
		}
		if _, err := a.run(ctx, "-n", st.Ref, "SET", Marker, name); err != nil {
			return datastore.Store{}, err
		}
		return st, nil
	}
	return datastore.Store{}, fmt.Errorf("%s has no free database for %s: all %d hold data; raise databases in its config (databases 64), or give the service mode shared",
		a.e.f.title, name, len(dbs))
}

// free are the databases name could claim, the one a hash of name prefers
// first, so a store claimed again after its marker was flushed tends to get
// its number back.
func (a *admin) free(dbs []db, name, from string) []int {
	var out []int
	for _, d := range dbs {
		ref := strconv.Itoa(d.n)
		if d.size == 0 && d.mark == "" && ref != a.s.Name && ref != from {
			out = append(out, d.n)
		}
	}
	if len(out) == 0 {
		return nil
	}
	sum := sha256.Sum256([]byte(name))
	i := int(binary.BigEndian.Uint32(sum[:4]) % uint32(len(out)))
	return append(out[i:], out[:i]...)
}

// copyScript copies one SCAN page of database ARGV[1] into ARGV[2] and
// returns the next cursor, so no script runs long.
const copyScript = `
redis.call('SELECT', ARGV[1])
local r = redis.call('SCAN', ARGV[3], 'COUNT', 500)
for _, k in ipairs(r[2]) do
  if k ~= KEYS[1] then redis.call('COPY', k, k, 'DB', ARGV[2], 'REPLACE') end
end
return r[1]`

// copy copies database from's keys into database n, a page at a time.
func (a *admin) copy(ctx context.Context, from string, n int) error {
	cursor := "0"
	for {
		next, err := a.eval(ctx, copyScript, from, strconv.Itoa(n), cursor)
		if err != nil {
			return err
		}
		if next == "0" {
			return nil
		}
		cursor = next
	}
}

// Drop empties the database marked name, finished or pending, so a
// database that is someone else's is never touched.
func (a *admin) Drop(ctx context.Context, name string) error {
	if name == a.s.Name {
		return nil
	}
	dbs, err := a.scan(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range dbs {
		if d.mark == name || d.mark == Pending+name {
			_, err := a.run(ctx, "-n", strconv.Itoa(d.n), "FLUSHDB", "ASYNC")
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
