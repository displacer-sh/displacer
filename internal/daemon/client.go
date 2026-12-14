package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/controller"
)

// Client talks to the daemon over its control socket.
type Client struct {
	http *http.Client
	sock string
}

// NewClient talks to the daemon serving on sock (config.Config.SocketPath).
func NewClient(sock string) *Client {
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}
	return &Client{http: &http.Client{Transport: tr}, sock: sock}
}

// ErrNotRunning is what a call returns when no daemon answers on the
// socket.
var ErrNotRunning = errors.New("the displacer daemon is not running (`displacer up` starts it, or `displacer daemon start`)")

// Running reports whether a daemon answers on the socket.
func (cl *Client) Running() bool {
	c, err := net.DialTimeout("unix", cl.sock, time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// Ensure starts the daemon in the background if it isn't running, logging to
// cfg.DaemonLogPath. envFile, if set, is passed on so the daemon reads the
// same settings as this command. The daemon runs in its own session so it
// outlives the terminal that started it. Ensure waits up to ten seconds for
// it to answer.
func (cl *Client) Ensure(cfg config.Config, envFile string) error {
	if cl.Running() {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return err
	}
	logf, err := os.OpenFile(cfg.DaemonLogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = logf.Close() }()
	args := []string{"daemon"}
	if envFile != "" {
		args = append([]string{"--env-file", envFile}, args...)
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start daemon: %w", err)
	}
	if err := cmd.Process.Release(); err != nil {
		return err
	}
	for i := 0; i < 100; i++ {
		if cl.Running() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("daemon did not start; see %s", cfg.DaemonLogPath())
}

// do sends in as JSON to the daemon and decodes its answer into out. A
// failed request becomes ErrNotRunning when nothing answers on the socket,
// and an answer other than 200 becomes its {"error": ...} message.
func (cl *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://displacer"+path, body)
	if err != nil {
		return err
	}
	resp, err := cl.http.Do(req)
	if err != nil {
		if !cl.Running() {
			return ErrNotRunning
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		var e struct{ Error string }
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return errors.New(e.Error)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Info is what the daemon runs: its node, machines, projects and coding
// agents.
func (cl *Client) Info(ctx context.Context) (Info, error) {
	var in Info
	return in, cl.do(ctx, "GET", "/v1/info", nil, &in)
}

// Stats is every machine's recent samples; last > 0 keeps the newest few.
func (cl *Client) Stats(ctx context.Context, last int) (Stats, error) {
	var s Stats
	return s, cl.do(ctx, "GET", "/v1/stats?last="+strconv.Itoa(last), nil, &s)
}

// Shutdown asks the daemon to stop. Its projects' containers keep running.
func (cl *Client) Shutdown(ctx context.Context) error {
	return cl.do(ctx, "POST", "/v1/shutdown", nil, nil)
}

// RecentEvents is the daemon's backlog of events, oldest first: one
// project's, or all of them when project is empty. It outlives restarts.
func (cl *Client) RecentEvents(ctx context.Context, project string) ([]controller.Event, error) {
	var out []controller.Event
	return out, cl.do(ctx, "GET", "/v1/events/recent?project="+url.QueryEscape(project), nil, &out)
}

// Events calls fn for each event (of one project, or all when project is
// empty) until ctx is done or the stream ends. ready is closed once the
// subscription is in place.
func (cl *Client) Events(ctx context.Context, project string, ready chan<- struct{}, fn func(controller.Event)) error {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://displacer/v1/events?project="+url.QueryEscape(project), nil)
	if err != nil {
		return err
	}
	resp, err := cl.http.Do(req)
	if ready != nil {
		close(ready)
	}
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		var e controller.Event
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			fn(e)
		}
	}
	return sc.Err()
}

// ResolveProject finds the running project that contains dir (the deepest
// project directory that is dir or one of its parents).
func (cl *Client) ResolveProject(ctx context.Context, dir string) (string, error) {
	in, err := cl.Info(ctx)
	if err != nil {
		return "", err
	}
	if dir == "" {
		dir = "."
	}
	best := ProjectFor(dir, in.Projects)
	if best == "" {
		if len(in.Projects) == 0 {
			return "", errors.New("no projects are running (start one with `displacer up`)")
		}
		names := make([]string, len(in.Projects))
		for i, p := range in.Projects {
			names[i] = p.Name
		}
		abs, _ := filepath.Abs(dir)
		return "", fmt.Errorf("no running project contains %s (running: %s); use --project", abs, strings.Join(names, ", "))
	}
	return best, nil
}

// AttachCoding lists a coding agent with the daemon until ctx ends or the
// daemon goes away, blocking all the while. It calls attached, if not nil,
// once the daemon has listed it, with the ID the daemon gave it (0 from a
// daemon too old to say). Ending by ctx is not an error.
func (cl *Client) AttachCoding(ctx context.Context, a CodingAgent, attached func(id int)) error {
	q := url.Values{"client": {a.Client}, "title": {a.Title}, "version": {a.Version}, "dir": {a.Dir}, "pid": {strconv.Itoa(a.PID)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://displacer/v1/coding/attach?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	resp, err := cl.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("attaching coding agent: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	if attached != nil {
		id, _ := strconv.Atoi(resp.Header.Get(codingIDHeader))
		attached(id)
	}
	_, err = io.Copy(io.Discard, resp.Body)
	if ctx.Err() != nil {
		return nil
	}
	return err
}
