package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/sealed"
	"displacer.sh/displacer/internal/trust"
)

// The socket API for the team: the device does the work; these decode
// requests and resolve names. Secret values pass through here (env set,
// and env show with reveal) but are never logged.

// post registers a POST route that decodes its body into T.
func post[T any](mux *http.ServeMux, pattern string, f func(ctx context.Context, in T) (any, error)) {
	mux.HandleFunc("POST "+pattern, func(w http.ResponseWriter, r *http.Request) {
		var in T
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, nil, err)
			return
		}
		out, err := f(r.Context(), in)
		writeJSON(w, out, err)
	})
}

// get registers a GET route.
func get(mux *http.ServeMux, pattern string, f func(r *http.Request) (any, error)) {
	mux.HandleFunc("GET "+pattern, func(w http.ResponseWriter, r *http.Request) {
		out, err := f(r)
		writeJSON(w, out, err)
	})
}

// Requests of the team API. Some are served only by a build whose
// Extension adds the team's routes; they're declared here so every build
// and the app's types agree on them.
type (
	// TeamCreateRequest makes a team owned by Identity. With no
	// ControlAddr its control plane runs inside the daemon.
	TeamCreateRequest struct {
		Name, Identity, PersonName string
		ControlAddr, ControlFP     string
	}
	// JoinRequest joins a team with an invitation's code, through its
	// control plane at ControlAddr showing certificate ControlFP.
	JoinRequest struct {
		Code, ControlAddr, ControlFP string
		// Invite is the invite as pasted, in place of the three above: a
		// token (device.InviteToken), whose hub pass puts this laptop on
		// the team's hub first, or an older build's whole command.
		Invite string
	}
	// MoveRequest moves a team of one's control plane to ControlAddr.
	MoveRequest struct{ ControlAddr, ControlFP string }
	// MinBuildRequest sets the team's minimum build; "" clears it.
	MinBuildRequest struct{ Build string }
	// RenameRequest renames the team.
	RenameRequest struct{ Name string }
	// MachineOffer adds the machine Name at Addr with the one-time Code
	// its agent printed.
	MachineOffer struct{ Name, Addr, Code string }
	// LeaveRequest leaves the team. NewCert also deletes this daemon's TLS
	// certificate and stops the daemon, which makes a new one when it next
	// starts: a revoked laptop needs one to join again.
	LeaveRequest struct{ NewCert bool }
	// MachineAddr sets where the team machine Name listens.
	MachineAddr struct{ Name, Addr string }
	// MachineTagRequest names a machine and its tags.
	MachineTagRequest struct {
		Name string
		Tags []string
	}
	// InviteRequest invites a person by Identity with Role, or with
	// Machine a machine named Name that joins through the control plane.
	InviteRequest struct {
		Identity, Name, Role string
		Machine              bool
	}
	// ApproveRequest approves, or with Refuse refuses, enrollment ID. Tags
	// are a machine's.
	ApproveRequest struct {
		ID     int64
		Refuse bool
		Tags   []string
	}
	// RoleRequest gives Person the Role.
	RoleRequest struct{ Person, Role string }
	// EnvRequest changes the sealed environment Name: values to set and
	// names to unset, and when given, the machine tags and whether
	// laptops it's sealed to.
	EnvRequest struct {
		Name    string
		Set     map[string]string
		Unset   []string
		Tags    *[]string
		Laptops *bool
	}
	nameRequest struct{ Name string }
	idRequest   struct{ ID string }
)

// MachineView is a team machine and whether this daemon is linked to it.
type MachineView struct {
	device.MachineInfo `tstype:",extends"`
	Connected          bool   `json:"connected"`
	Path               string `json:"path,omitempty"`
	// Host names its host for its vendor mark ("hetzner", "aws", …); ""
	// when nothing says. While it is down, Why says why in words and Fix
	// what fixes it, as /v1/info's agents do.
	Host string `json:"host,omitempty"`
	Why  string `json:"why,omitempty"`
	Fix  string `json:"fix,omitempty"`
}

// PersonView is a person and their current devices.
type PersonView struct {
	trust.Person
	Devices int  `json:"devices"`
	Admin   bool `json:"admin"`
}

// DeviceView is a device, and whether it is this one.
type DeviceView struct {
	trust.Device
	Owner string `json:"owner"` // the person's identity
	This  bool   `json:"this"`
}

// EnvView is an environment's names, and values when revealed.
type EnvView struct {
	trust.Env
	Names  []string          `json:"names"`
	Values map[string]string `json:"values,omitempty"`
}

// teamRoutes serves the team routes of the open core: creating and
// leaving a team, its minimum build, a machine's tags and address, new
// machines and environments. Offer, confirm, cancel and rm are
// machineRoutes', over Backend. Setting a machine's address drops its link
// so it relinks there.
func (d *Daemon) teamRoutes(mux *http.ServeMux) {
	post(mux, "/v1/team/create", d.createTeam)
	post(mux, "/v1/team/leave", func(_ context.Context, in LeaveRequest) (any, error) { return nil, d.leaveTeam(in) })
	post(mux, "/v1/team/minbuild", func(ctx context.Context, in MinBuildRequest) (any, error) {
		if err := d.dev.SetMinBuild(ctx, in.Build); err != nil {
			return nil, err
		}
		return d.dev.Summary()
	})
	post(mux, "/v1/team/rename", func(ctx context.Context, in RenameRequest) (any, error) {
		if err := d.dev.Rename(ctx, in.Name); err != nil {
			return nil, err
		}
		return d.dev.Summary()
	})
	d.repoRoutes(mux)
	post(mux, "/v1/machines/tag", func(ctx context.Context, in MachineTagRequest) (any, error) {
		return nil, d.dev.TagMachine(ctx, in.Name, in.Tags)
	})
	post(mux, "/v1/machines/addr", func(_ context.Context, in MachineAddr) (any, error) {
		if err := d.dev.SetMachineAddr(in.Name, in.Addr); err != nil {
			return nil, err
		}
		d.mesh.RemoveLink(in.Name)
		d.linkAll()
		return nil, nil
	})
	d.newMachineRoutes(mux)
	d.envRoutes(mux)
}

// createTeam makes a team, with its control plane at in.ControlAddr or in
// the daemon, and forgets that the user left one.
func (d *Daemon) createTeam(ctx context.Context, in TeamCreateRequest) (any, error) {
	co := device.CreateOptions{Name: in.Name, Identity: in.Identity, PersonName: in.PersonName}
	if in.ControlAddr != "" {
		ref, err := d.ResolveControl(ctx, in.ControlAddr, in.ControlFP)
		if err != nil {
			return nil, err
		}
		co.Control = &ref
	}
	if err := d.dev.Create(ctx, co); err != nil {
		return nil, err
	}
	_ = os.Remove(filepath.Join(TeamDir(d.cfg.Dir), leftMarker))
	d.linkAll()
	return d.dev.Summary()
}

// leaveTeam leaves the team, or cancels a join, and marks the team
// directory so no team of one is made by itself. With in.NewCert it also
// deletes the certificate and stops the daemon.
func (d *Daemon) leaveTeam(in LeaveRequest) error {
	_, joining := d.dev.PendingJoin()
	switch {
	case d.dev.InTeam() || joining:
		if err := d.dev.Leave(); err != nil {
			return err
		}
		d.linkAll()
		if err := os.WriteFile(filepath.Join(TeamDir(d.cfg.Dir), leftMarker), nil, 0o600); err != nil {
			return err
		}
	case !in.NewCert:
		return device.ErrNoTeam
	}
	if !in.NewCert {
		return nil
	}
	if err := os.RemoveAll(IdentityDir(d.cfg.Dir)); err != nil {
		return err
	}
	d.note("deleted this daemon's certificate; stopping, a new one is made at the next start")
	go func() { time.Sleep(100 * time.Millisecond); d.stop() }()
	return nil
}

// machineViews is the team's machines with their links.
func (d *Daemon) machineViews() ([]MachineView, error) {
	ms, err := d.dev.Machines()
	if err != nil {
		return nil, err
	}
	links := map[string]bool{}
	paths := map[string]string{}
	for _, l := range d.mesh.Links() {
		links[l.Name], paths[l.Name] = l.Connected, describePath(l)
	}
	out := make([]MachineView, 0, len(ms))
	for _, m := range ms {
		v := MachineView{MachineInfo: m, Connected: links[m.Name]}
		if v.Connected {
			v.Path = paths[m.Name]
		}
		out = append(out, v)
	}
	return out, nil
}

// envRoutes serves the team's sealed environments. Values pass through
// here (set, and show with reveal) but are never logged.
func (d *Daemon) envRoutes(mux *http.ServeMux) {
	get(mux, "/v1/envs", func(*http.Request) (any, error) { return d.dev.Envs() })
	post(mux, "/v1/envs/set", func(ctx context.Context, in EnvRequest) (any, error) {
		return d.dev.SetEnv(ctx, device.EnvChange{Name: in.Name, Set: in.Set, Unset: in.Unset, Tags: in.Tags, Laptops: in.Laptops})
	})
	get(mux, "/v1/envs/{name}", func(r *http.Request) (any, error) {
		name := r.PathValue("name")
		reveal, _ := strconv.ParseBool(r.URL.Query().Get("reveal"))
		st, err := d.dev.State()
		if err != nil {
			return nil, err
		}
		e, ok := st.Env(name)
		if !ok {
			return nil, errors.Join(ErrNotFound, errors.New("no environment "+name))
		}
		values, err := d.dev.EnvValues(r.Context(), name)
		if err != nil {
			return nil, err
		}
		v := EnvView{Env: e, Names: sealed.Names(values)}
		if reveal {
			v.Values = values
		}
		return v, nil
	})
}

// dropEnrolling removes the link a machine was added over through the hub
// (dialMachine), which carries its join code and no credential.
func (d *Daemon) dropEnrolling(name string) {
	if spec, ok := d.mesh.Spec(name); ok && spec.Kind == device.ControlKind && !spec.Dial {
		d.mesh.RemoveLink(name)
	}
}
