package node

import (
	"archive/tar"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"displacer.sh/displacer/internal/dockerapi"
	"displacer.sh/displacer/internal/dockerengine"
)

// fakeDocker is a Docker Engine API, just enough of it for the runtime's
// containers, exec, networks, volumes and images, kept in memory.
type fakeDocker struct {
	mu         sync.Mutex
	containers map[string]*fakeContainer                   // by name
	networks   map[string]map[string]string                // name -> labels
	volumes    map[string]bool                             // names
	images     map[string]bool                             // tags
	exposed    map[string][]string                         // tag -> its config's ExposedPorts ("5432/tcp")
	execs      map[string]fakeExec                         // by exec ID
	psql       func(container, sql string) string          // what a psql -c prints; nil: ""
	execOut    func(container string, cmd []string) string // what any other exec prints; nil: ""
	ran        []fakeExec                                  // every exec, in order
	created    []fakeCreate                                // every container created
	jobExit    int                                         // the code a job container exits with when started
	pulls      []fakePull                                  // every image pull, in order
	stops      []string                                    // every container stopped, in order
}

// fakePull is one image pull: what was asked for, with which X-Registry-Auth,
// for which platform ("" for the engine's own).
type fakePull struct{ Ref, Auth, Platform string }

type fakeContainer struct {
	name, image string
	labels      map[string]string
	running     bool
	exitCode    int      // once exited: a job that ran
	ran         bool     // a job that has run and exited
	volumes     []string // named volumes it mounts writable
	// files are what was copied in, by path, and copiedRunning whether
	// any copy came once it was running.
	files         map[string]*tar.Header
	data          map[string][]byte
	copiedRunning bool
}

type fakeExec struct {
	container string
	cmd       []string
}

type fakeCreate struct {
	Name    string
	User    string
	Env     []string
	Labels  map[string]string
	Restart string // HostConfig.RestartPolicy.Name
	// WorkingDir, CapAdd and Platform stand for the compose options.
	WorkingDir string
	CapAdd     []string
	Platform   string // the create's platform query
	// NetworkMode is HostConfig.NetworkMode, and Networks the networks
	// NetworkingConfig names.
	NetworkMode string
	Networks    []string
	// Exposed is the create's ExposedPorts: the ports it publishes.
	Exposed []string
	// Aliases are its names on the networks it joins.
	Aliases []string
}

// newFakeDocker serves a fakeDocker and returns it with a client for it.
func newFakeDocker(t *testing.T) (*fakeDocker, *dockerengine.Engine) {
	t.Helper()
	f := &fakeDocker{containers: map[string]*fakeContainer{}, networks: map[string]map[string]string{},
		volumes: map[string]bool{}, images: map[string]bool{}, execs: map[string]fakeExec{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	c, err := dockerapi.New("tcp://" + strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return f, dockerengine.New(c, "")
}

func (f *fakeDocker) add(name string, labels map[string]string, running bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.containers[name] = &fakeContainer{name: name, image: "img", labels: labels, running: running}
}

var apiVersion = regexp.MustCompile(`^/v[0-9.]+`)

func (f *fakeDocker) serve(w http.ResponseWriter, req *http.Request) {
	path := apiVersion.ReplaceAllString(req.URL.Path, "")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case parts[0] == "_ping":
		w.Header().Set("Api-Version", "1.47")
		_, _ = w.Write([]byte("OK"))
	case parts[0] == "containers":
		f.serveContainers(w, req, parts)
	case parts[0] == "exec":
		f.serveExec(w, req, parts)
	case parts[0] == "networks":
		f.serveNetworks(w, req, parts)
	case parts[0] == "volumes" && len(parts) == 1:
		var vs []map[string]string
		for v := range f.volumes {
			vs = append(vs, map[string]string{"Name": v})
		}
		reply(w, map[string]any{"Volumes": vs})
	case parts[0] == "volumes" && req.Method == http.MethodDelete:
		f.remove(w, f.volumes, parts[1])
	case parts[0] == "images" && parts[1] == "create" && req.Method == http.MethodPost:
		q := req.URL.Query()
		ref := q.Get("fromImage") + ":" + q.Get("tag")
		f.pulls = append(f.pulls, fakePull{Ref: ref, Auth: req.Header.Get("X-Registry-Auth"), Platform: q.Get("platform")})
		f.images[ref] = true
		reply(w, map[string]string{"status": "pulled"})
	case parts[0] == "images" && len(parts) > 2 && parts[len(parts)-1] == "json" && req.Method == http.MethodGet:
		if !f.images[strings.Join(parts[1:len(parts)-1], "/")] {
			http.Error(w, `{"message":"No such image"}`, http.StatusNotFound)
			return
		}
		ports := map[string]struct{}{}
		for _, p := range f.exposed[strings.Join(parts[1:len(parts)-1], "/")] {
			ports[p] = struct{}{}
		}
		reply(w, map[string]any{"Id": "sha256:1", "Size": 1, "Config": map[string]any{"ExposedPorts": ports}})
	case parts[0] == "images" && parts[1] == "json":
		var tags []string
		for t := range f.images {
			tags = append(tags, t)
		}
		reply(w, []map[string]any{{"Id": "sha256:1", "RepoTags": tags}})
	case parts[0] == "images" && req.Method == http.MethodDelete:
		name := strings.Join(parts[1:], "/")
		f.remove(w, f.images, name)
	default:
		http.Error(w, `{"message":"not faked"}`, http.StatusNotImplemented)
	}
}

func (f *fakeDocker) serveContainers(w http.ResponseWriter, req *http.Request, parts []string) {
	if parts[1] == "json" { // list
		want := labelFilter(req)
		var out []map[string]any
		for _, c := range f.containers {
			if hasLabels(c.labels, want) {
				state, status := "exited", "Exited (137) 1 second ago"
				if c.running {
					state, status = "running", "Up 1 second"
				} else if c.ran {
					status = fmt.Sprintf("Exited (%d) 1 second ago", c.exitCode)
				}
				out = append(out, map[string]any{"Id": "id-" + c.name, "Names": []string{"/" + c.name},
					"Labels": c.labels, "State": state, "Status": status, "Image": c.image})
			}
		}
		reply(w, out)
		return
	}
	if parts[1] == "create" {
		var body struct {
			Image        string
			User         string
			ExposedPorts map[string]struct{}
			Env          []string
			Labels       map[string]string
			WorkingDir   string
			HostConfig   struct {
				RestartPolicy struct{ Name string }
				CapAdd        []string
				NetworkMode   string
			}
			NetworkingConfig struct {
				EndpointsConfig map[string]struct{ Aliases []string }
			}
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		name := req.URL.Query().Get("name")
		f.containers[name] = &fakeContainer{name: name, image: body.Image, labels: body.Labels}
		f.created = append(f.created, fakeCreate{Name: name, User: body.User, Env: body.Env, Labels: body.Labels,
			Restart: body.HostConfig.RestartPolicy.Name, WorkingDir: body.WorkingDir, CapAdd: body.HostConfig.CapAdd,
			Platform: req.URL.Query().Get("platform"), NetworkMode: body.HostConfig.NetworkMode,
			Networks: slices.Sorted(maps.Keys(body.NetworkingConfig.EndpointsConfig)),
			Exposed:  slices.Sorted(maps.Keys(body.ExposedPorts))})
		for _, ep := range body.NetworkingConfig.EndpointsConfig {
			f.created[len(f.created)-1].Aliases = append(f.created[len(f.created)-1].Aliases, ep.Aliases...)
		}
		reply(w, map[string]string{"Id": "id-" + name})
		return
	}
	name := strings.TrimPrefix(parts[1], "id-")
	c := f.containers[name]
	if c == nil {
		http.Error(w, `{"message":"No such container"}`, http.StatusNotFound)
		return
	}
	switch {
	case req.Method == http.MethodDelete:
		delete(f.containers, name)
		w.WriteHeader(http.StatusNoContent)
	case len(parts) == 2 || parts[2] == "json":
		status := "exited"
		if c.running {
			status = "running"
		}
		var mounts []map[string]any
		for _, v := range c.volumes {
			mounts = append(mounts, map[string]any{"Type": "volume", "Name": v, "RW": true})
		}
		reply(w, map[string]any{"Id": "id-" + name, "Name": "/" + name,
			"State": map[string]any{"Status": status, "Running": c.running, "ExitCode": c.exitCode,
				"Health": map[string]string{"Status": "healthy"}},
			"Config": map[string]any{"Image": c.image, "Labels": c.labels}, "Mounts": mounts})
	case parts[2] == "start" && runsOnce(c.labels): // runs and exits at once
		c.ran, c.exitCode = true, f.jobExit
		w.WriteHeader(http.StatusNoContent)
	case parts[2] == "start":
		c.running = true
		w.WriteHeader(http.StatusNoContent)
	case parts[2] == "stop":
		c.running = false
		f.stops = append(f.stops, name)
		w.WriteHeader(http.StatusNoContent)
	case parts[2] == "archive" && req.Method == http.MethodPut:
		f.copyIn(c, req.Body)
		w.WriteHeader(http.StatusOK)
	case parts[2] == "exec":
		var body struct{ Cmd []string }
		_ = json.NewDecoder(req.Body).Decode(&body)
		id := "exec" + string(rune('a'+len(f.execs)))
		f.execs[id] = fakeExec{container: name, cmd: body.Cmd}
		reply(w, map[string]string{"Id": id})
	default:
		http.Error(w, `{"message":"not faked"}`, http.StatusNotImplemented)
	}
}

// serveExec runs an exec: psql commands print what f.psql says.
func (f *fakeDocker) serveExec(w http.ResponseWriter, req *http.Request, parts []string) {
	e, ok := f.execs[parts[1]]
	if !ok {
		http.Error(w, `{"message":"No such exec instance"}`, http.StatusNotFound)
		return
	}
	if len(parts) > 2 && parts[2] == "json" {
		reply(w, map[string]any{"ExitCode": 0})
		return
	}
	f.ran = append(f.ran, e)
	var out string
	if f.psql != nil && e.cmd[0] == "psql" {
		for i, a := range e.cmd {
			if a == "-c" && i+1 < len(e.cmd) {
				out += f.psql(e.container, e.cmd[i+1])
			}
		}
	} else if f.execOut != nil {
		out += f.execOut(e.container, e.cmd)
	}
	_, _ = io.Copy(io.Discard, req.Body) // unread, it would reset the connection on close
	conn, buf, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	_, _ = buf.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
	if out != "" {
		hdr := make([]byte, 8)
		hdr[0] = 1 // stdout
		binary.BigEndian.PutUint32(hdr[4:], uint32(len(out)))
		_, _ = buf.Write(append(hdr, out...))
	}
	_ = buf.Flush()
}

func (f *fakeDocker) serveNetworks(w http.ResponseWriter, req *http.Request, parts []string) {
	switch {
	case len(parts) == 1:
		want := labelFilter(req)
		var out []map[string]any
		for n, l := range f.networks {
			if hasLabels(l, want) {
				out = append(out, map[string]any{"Name": n, "Labels": l})
			}
		}
		reply(w, out)
	case parts[1] == "create":
		var body struct {
			Name   string
			Labels map[string]string
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		f.networks[body.Name] = body.Labels
		reply(w, map[string]string{"Id": body.Name})
	case req.Method == http.MethodDelete:
		if _, ok := f.networks[parts[1]]; !ok {
			http.Error(w, `{"message":"No such network"}`, http.StatusNotFound)
			return
		}
		delete(f.networks, parts[1])
		w.WriteHeader(http.StatusNoContent)
	case len(parts) == 2:
		if _, ok := f.networks[parts[1]]; !ok {
			http.Error(w, `{"message":"No such network"}`, http.StatusNotFound)
			return
		}
		// Where the host can't reach containers on loopback (Linux, CI), a
		// proxy listens on the gateway, so give one every host can bind.
		reply(w, map[string]any{"Name": parts[1], "IPAM": map[string]any{"Config": []map[string]string{{"Subnet": "127.0.0.0/8", "Gateway": "127.0.0.1"}}}})
	default:
		w.WriteHeader(http.StatusOK)
	}
}

func (f *fakeDocker) remove(w http.ResponseWriter, set map[string]bool, name string) {
	if !set[name] {
		http.Error(w, `{"message":"No such object"}`, http.StatusNotFound)
		return
	}
	delete(set, name)
	if strings.Contains(name, ":") { // an image
		reply(w, []map[string]string{{"Untagged": name}})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// labelFilter is the "label" filter of a list request: "key=value"s.
func labelFilter(req *http.Request) []string {
	var filters map[string]map[string]bool
	_ = json.Unmarshal([]byte(req.URL.Query().Get("filters")), &filters)
	var out []string
	for l := range filters["label"] {
		out = append(out, l)
	}
	return out
}

func hasLabels(have map[string]string, want []string) bool {
	for _, kv := range want {
		k, v, _ := strings.Cut(kv, "=")
		if have[k] != v {
			return false
		}
	}
	return true
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// copyIn records the files of a tar archive copied into c.
func (f *fakeDocker) copyIn(c *fakeContainer, r io.Reader) {
	if c.files == nil {
		c.files, c.data = map[string]*tar.Header{}, map[string][]byte{}
	}
	c.copiedRunning = c.copiedRunning || c.running
	tr := tar.NewReader(r)
	for {
		hd, err := tr.Next()
		if err != nil {
			return
		}
		b, _ := io.ReadAll(tr)
		c.files["/"+hd.Name], c.data["/"+hd.Name] = hd, b
	}
}
