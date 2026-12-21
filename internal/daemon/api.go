package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"displacer.sh/displacer/internal/controller"
)

// serve starts the control API on the unix socket. The socket lives in the
// user's config directory (mode 0700), so only this user can reach it. It
// refuses to start if another daemon already answers on the socket. The
// routes are the daemon's own, then a build's extensions, then the ones the
// app's UI shares with the in-process backend (Routes).
func (d *Daemon) serve() (io.Closer, error) {
	sock := d.cfg.SocketPath()
	if c, err := net.Dial("unix", sock); err == nil {
		_ = c.Close()
		return nil, fmt.Errorf("a displacer daemon is already running (%s)", sock)
	}
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(sock, 0o600)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/shutdown", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"ok": true}, nil)
		go func() { time.Sleep(100 * time.Millisecond); d.stop() }()
	})
	mux.HandleFunc("GET /v1/events", d.handleEvents)
	mux.HandleFunc("POST /v1/coding/attach", d.handleCodingAttach)
	d.registerCodingCalls(mux)
	d.teamRoutes(mux)
	for _, ext := range d.exts {
		ext(d, mux)
	}
	d.agentLogRoutes(mux)
	d.runRoutes(mux)
	d.benchRoutes(mux)
	Routes(mux, d)
	projectRoutes(mux, d)
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	return srv, nil
}

// projectRoutes serves /v1/projects: up, down, advice and its apply, a
// coding agent's need and done, and pruning a project's databases.
func projectRoutes(mux *http.ServeMux, d *Daemon) {
	mux.HandleFunc("POST /v1/projects", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			File   string `json:"file"`
			Remote string `json:"remote"`
			Reset  bool   `json:"reset"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, nil, err)
			return
		}
		st, err := d.Up(r.Context(), req.File, req.Remote, req.Reset)
		writeJSON(w, st, err)
	})
	mux.HandleFunc("DELETE /v1/projects/{name}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"ok": true}, d.Down(r.Context(), r.PathValue("name")))
	})
	mux.HandleFunc("GET /v1/projects/{name}/advice", func(w http.ResponseWriter, r *http.Request) {
		c, err := d.controller(r.PathValue("name"))
		if err != nil {
			writeJSON(w, nil, err)
			return
		}
		writeJSON(w, map[string]any{"advice": c.Advise(r.Context())}, nil)
	})
	mux.HandleFunc("POST /v1/projects/{name}/apply", func(w http.ResponseWriter, r *http.Request) {
		c, err := d.controller(r.PathValue("name"))
		if err != nil {
			writeJSON(w, nil, err)
			return
		}
		var req struct{ IDs []string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, nil, err)
			return
		}
		res, err := c.Apply(r.Context(), req.IDs)
		writeJSON(w, res, err)
	})
	mux.HandleFunc("POST /v1/projects/{name}/need", func(w http.ResponseWriter, r *http.Request) {
		c, err := d.controller(r.PathValue("name"))
		if err != nil {
			writeJSON(w, nil, err)
			return
		}
		var req struct{ Service, Intent string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, nil, err)
			return
		}
		var res controller.NeedResult
		if req.Intent == "done" {
			res, err = c.Done(r.Context(), req.Service)
		} else {
			res, err = c.Need(r.Context(), req.Service, req.Intent)
		}
		writeJSON(w, res, err)
	})
	mux.HandleFunc("POST /v1/projects/{name}/databases/prune", func(w http.ResponseWriter, r *http.Request) {
		res, err := d.PruneDatabases(r.Context(), r.PathValue("name"), r.URL.Query().Get("dry_run") == "1")
		writeJSON(w, map[string]any{"databases": res}, err)
	})
}

// handleEvents streams events as newline-delimited JSON until the client
// goes away. ?project= limits it to one project.
func (d *Daemon) handleEvents(w http.ResponseWriter, r *http.Request) {
	ch, unsubscribe := d.subscribe(r.URL.Query().Get("project"))
	defer unsubscribe()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	if fl != nil {
		fl.Flush()
	}
	enc := json.NewEncoder(w)
	for {
		select {
		case e := <-ch:
			if enc.Encode(e) != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		case <-r.Context().Done():
			return
		}
	}
}

// ErrCodeTaken is an error's "code" when a move was refused because the
// target has data of its own in the service's volumes (409): sent again
// with keepAside, it moves anyway and keeps that data under a dated name.
const ErrCodeTaken = "taken"

// writeJSON answers with v as JSON, or with err as {"error": ...}: 404 for
// ErrNotFound, 409 with "code" ErrCodeTaken for a move refused over the
// target's own data, and 400 for anything else.
func writeJSON(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code, body := http.StatusBadRequest, map[string]string{"error": err.Error()}
		switch {
		case errors.Is(err, ErrNotFound):
			code = http.StatusNotFound
		case controller.IsTaken(err):
			// the target has data of its own: a client can offer to move
			// anyway with keepAside
			code, body["code"] = http.StatusConflict, ErrCodeTaken
		}
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body)
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}
