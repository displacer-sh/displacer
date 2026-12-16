package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"displacer.sh/displacer/internal/controller"
)

// A person can measure the link to a team machine: how long a round trip
// takes and how fast data moves each way over the link displacer itself
// uses, so a slow move can be told apart from a slow network.

// DefaultBenchBytes is how much a bench sends each way unless asked.
const DefaultBenchBytes = 32 << 20

// MachineBenchRequest is how much to send each way; 0 for DefaultBenchBytes.
type MachineBenchRequest struct {
	Bytes int64 `json:"bytes,omitempty"`
}

// MachineBench is what a bench of the link to a machine measured.
type MachineBench struct {
	Machine string `json:"machine"`
	// Path is how the link reached the machine: direct, p2p or relay.
	Path string `json:"path,omitempty"`
	Via  string `json:"via,omitempty"` // the relay, for a relayed link
	controller.BenchResult
	// LocalUDPBuffer is the receive buffer this computer's hole-punching
	// socket got, as its kernel reports it; 0 when it can't tell.
	LocalUDPBuffer int `json:"localUdpBuffer,omitempty"`
}

// benchRoutes serves POST /v1/machines/{name}/bench.
func (d *Daemon) benchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/machines/{name}/bench", func(w http.ResponseWriter, r *http.Request) {
		var in MachineBenchRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, nil, err)
			return
		}
		res, err := d.benchMachine(r.Context(), r.PathValue("name"), in)
		writeJSON(w, res, err)
	})
}

// benchMachine measures the link to machine.
func (d *Daemon) benchMachine(ctx context.Context, machine string, in MachineBenchRequest) (MachineBench, error) {
	out := MachineBench{Machine: machine}
	switch {
	case machine == d.nodeName || machine == "local":
		return out, fmt.Errorf("%s is this computer: there's no link to measure", d.nodeName)
	case isHubAgent(machine):
		return out, errors.New("a hub only relays: bench a machine whose link goes through it")
	}
	size := in.Bytes
	if size == 0 {
		size = DefaultBenchBytes
	}
	if err := (nodes{d}).Ensure(ctx, machine); err != nil {
		return out, err
	}
	for _, l := range d.mesh.Links() {
		if l.Name == machine {
			out.Path, out.Via = string(l.Path), l.Via
		}
	}
	res, err := controller.NewRemoteNode(machine, d.mesh.Peer).Bench(ctx, size)
	out.BenchResult = res
	out.LocalUDPBuffer = d.mesh.UDPBuffer()
	if err != nil {
		return out, fmt.Errorf("%s: %w", machine, err)
	}
	return out, nil
}

// MachineBench measures the link to a team machine (the CLI's `machine
// bench`).
func (cl *Client) MachineBench(ctx context.Context, machine string, in MachineBenchRequest) (MachineBench, error) {
	var out MachineBench
	return out, cl.do(ctx, "POST", "/v1/machines/"+url.PathEscape(machine)+"/bench", in, &out)
}
