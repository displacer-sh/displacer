package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/wire"
)

// A person can read a team machine's own log: the agent process's
// records, not its containers' output. The agent keeps its recent records
// and masks secrets in them. Owners and admins only.

// MachineLogsRequest is which of a machine's own log records to read.
type MachineLogsRequest struct {
	Tail   int           `json:"tail,omitempty"`   // the newest this many; 0 for all it keeps
	Since  time.Time     `json:"since,omitzero"`   // none older than this
	Within time.Duration `json:"within,omitempty"` // none older than this long ago, by the machine's clock
	Level  string        `json:"level,omitempty"`  // the lowest level: debug, info, warn or error
	Follow bool          `json:"follow,omitempty"` // keep sending new records
}

// MachineLogLine is one line of a machine's log stream: a record, or the
// error that ended the stream. A record marked end says the backlog is
// done. Without follow the stream ends there.
type MachineLogLine struct {
	wire.LogRecord
	Error string `json:"error,omitempty"`
}

// agentLogRoutes serves POST /v1/machines/{name}/logs.
func (d *Daemon) agentLogRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/machines/{name}/logs", d.handleMachineLogs)
}

// handleMachineLogs streams a machine's log as newline-delimited JSON
// (MachineLogLine) until the backlog is sent, or with follow until the
// client goes away. A refusal before the stream starts is a plain error.
func (d *Daemon) handleMachineLogs(w http.ResponseWriter, r *http.Request) {
	var in MachineLogsRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, nil, err)
		return
	}
	machine := r.PathValue("name")
	c, err := d.openMachineLogs(r.Context(), machine, in)
	if err != nil {
		writeJSON(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	err = controller.ReadLogs(r.Context(), c, in.Follow, func(rec wire.LogRecord) error {
		if err := enc.Encode(MachineLogLine{LogRecord: rec}); err != nil {
			return err
		}
		if fl != nil {
			fl.Flush()
		}
		return nil
	})
	if err != nil && r.Context().Err() == nil {
		_ = enc.Encode(MachineLogLine{Error: fmt.Sprintf("%s: %v", machine, err)})
	}
}

// openMachineLogs opens a stream of machine's own log.
func (d *Daemon) openMachineLogs(ctx context.Context, machine string, in MachineLogsRequest) (net.Conn, error) {
	switch {
	case machine == d.nodeName || machine == "local":
		return nil, fmt.Errorf("%s is this computer: its daemon's log is %s", d.nodeName, d.cfg.DaemonLogPath())
	case isHubAgent(machine):
		return nil, errors.New("a hub's log isn't read from here: read it on its own machine (journalctl -u displacer-hub)")
	}
	if err := (nodes{d}).Ensure(ctx, machine); err != nil {
		return nil, err
	}
	c, err := controller.NewRemoteNode(machine, d.mesh.Peer).OpenAgentLogs(ctx, wire.AgentLogsParams{
		Tail: in.Tail, Since: in.Since, Within: in.Within, Level: in.Level, Follow: in.Follow})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", machine, err)
	}
	return c, nil
}

// MachineLogs reads a team machine's own log (the CLI's `machine logs`),
// calling fn for each record, the end-of-backlog marker included. It
// returns nil once the backlog is read (without follow) or when ctx ends.
func (cl *Client) MachineLogs(ctx context.Context, machine string, in MachineLogsRequest, fn func(wire.LogRecord) error) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://displacer/v1/machines/"+url.PathEscape(machine)+"/logs", bytes.NewReader(b))
	if err != nil {
		return err
	}
	resp, err := cl.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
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
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var line MachineLogLine
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			return err
		}
		if line.Error != "" {
			return errors.New(line.Error)
		}
		if err := fn(line.LogRecord); err != nil {
			return err
		}
		if line.End && !in.Follow {
			return nil
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return errors.New("the daemon ended the log stream")
}
