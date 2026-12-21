package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"

	"displacer.sh/displacer/internal/controller"
)

// A command run in a service, wherever it runs (displacer run): its output
// streams back as it prints, then how it ended.

// RunLine is one line of a run's stream: some of what the command printed,
// or how it ended. The last line has Done set, with the exit status, or
// Error when the command couldn't be run or followed to its end.
type RunLine struct {
	Stdout []byte `json:"stdout,omitempty"`
	Stderr []byte `json:"stderr,omitempty"`
	Done   bool   `json:"done,omitempty"`
	Exit   int    `json:"exit,omitempty"`
	Error  string `json:"error,omitempty"`
}

// runRoutes serves POST /v1/projects/{name}/run.
func (d *Daemon) runRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/projects/{name}/run", d.handleRun)
}

// handleRun runs the command in the body (controller.RunRequest) and
// streams its output as newline-delimited JSON (RunLine). A refusal
// before it starts is a plain error. The client going away cancels it.
func (d *Daemon) handleRun(w http.ResponseWriter, r *http.Request) {
	var in controller.RunRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, nil, err)
		return
	}
	c, err := d.controller(r.PathValue("name"))
	if err != nil {
		writeJSON(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	out := &runStream{enc: json.NewEncoder(w)}
	out.fl, _ = w.(http.Flusher)
	code, err := c.Run(r.Context(), in, out.writer(false), out.writer(true))
	end := RunLine{Done: true, Exit: code}
	if err != nil {
		end = RunLine{Done: true, Error: err.Error()}
	}
	_ = out.send(end)
}

// runStream writes RunLines to an HTTP response, one writer at a time.
type runStream struct {
	mu  sync.Mutex
	enc *json.Encoder
	fl  http.Flusher
}

func (s *runStream) send(l RunLine) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.enc.Encode(l); err != nil {
		return err
	}
	if s.fl != nil {
		s.fl.Flush()
	}
	return nil
}

func (s *runStream) writer(stderr bool) io.Writer {
	return writerFunc(func(b []byte) (int, error) {
		l := RunLine{Stdout: b}
		if stderr {
			l = RunLine{Stderr: b}
		}
		if err := s.send(l); err != nil {
			return 0, err
		}
		return len(b), nil
	})
}

// writerFunc is a func as an io.Writer.
type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// Run runs a command in one of project's services, wherever it runs,
// copying what it prints to stdout and stderr, and returns its exit
// status. Ending ctx cancels it.
func (cl *Client) Run(ctx context.Context, project string, in controller.RunRequest, stdout, stderr io.Writer) (int, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://displacer/v1/projects/"+url.PathEscape(project)+"/run", bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	resp, err := cl.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if !cl.Running() {
			return 0, ErrNotRunning
		}
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		var e struct{ Error string }
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return 0, errors.New(e.Error)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		var l RunLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			return 0, err
		}
		if len(l.Stdout) > 0 {
			if _, err := stdout.Write(l.Stdout); err != nil {
				return 0, err
			}
		}
		if len(l.Stderr) > 0 {
			if _, err := stderr.Write(l.Stderr); err != nil {
				return 0, err
			}
		}
		if l.Done {
			if l.Error != "" {
				return 0, errors.New(l.Error)
			}
			return l.Exit, nil
		}
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	return 0, errors.New("the daemon ended the run's stream before the command ended")
}
