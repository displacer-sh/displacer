package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/kube"
	"displacer.sh/displacer/internal/machine"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/provision"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/version"
)

// controlWait bounds waiting for the control plane's link.
const controlWait = 30 * time.Second

// checkJoinFlags checks the flags for enrolling through a control plane,
// splitting a TEAM:CODE code.
func checkJoinFlags(o *agentOpts) error {
	if team, code, ok := strings.Cut(o.join, ":"); ok && o.team == "" {
		o.team, o.join = team, code
	}
	switch {
	case o.join == "" && (o.control != "" || o.controlFP != "" || o.team != ""):
		return errors.New("--team, --control and --control-fp go with --join")
	case o.join == "":
		return nil
	case o.team == "" || o.control == "":
		return errors.New("--join needs the team (--team or TEAM:CODE) and --control")
	case !trust.ValidTLS(o.controlFP):
		return errors.New("--join needs --control-fp: the control plane's certificate fingerprint, as `displacer control` prints it")
	case strings.HasPrefix(o.control, "hub:") && o.hub == "":
		return errors.New("--control hub:NAME needs --hub")
	}
	return nil
}

// openMachine opens this agent's place in its team, in <state>/team, with
// the join credential DISPLACER_AGENT_PROVISION gives, if any. If the
// machine is already in a team with that credential, it joined and the
// agent stopped before it could take the credential out of its env file,
// so openMachine does that now.
func openMachine(e *env, o agentOpts, id *tunnel.Identity) (*machine.Machine, error) {
	var prov *provision.Credential
	if s := e.cfg.Agent.Provision; s != "" {
		c, err := provision.Parse(s)
		if err != nil {
			return nil, err
		}
		switch {
		case o.join != "":
			return nil, errors.New("--join and DISPLACER_AGENT_PROVISION are two ways to join: use one")
		case o.hub == "":
			return nil, errors.New("DISPLACER_AGENT_PROVISION needs DISPLACER_HUB: the laptop that made it adds this machine through the hub")
		}
		prov = &c
	}
	mach, err := machine.Open(machine.Options{Dir: filepath.Join(o.stateDir, "team"), Name: o.name,
		TLS: id.Fingerprint, Log: e.log, Build: version.Version, Provision: prov,
		Joined: func() { forgetProvision(e) }})
	if err != nil {
		return nil, err
	}
	if o.join != "" && mach.Team() != "" {
		mach.Close()
		return nil, fmt.Errorf("this machine is already in team %s (%s)", mach.TeamName(), mach.Team())
	}
	if prov != nil && mach.Team() != "" {
		forgetProvision(e)
	}
	return mach, nil
}

// forgetProvision takes the spent join credential out of the agent's env
// file once the machine is in a team. It would never work again, but the
// file outlives it, and backups and copies of it shouldn't carry it.
func forgetProvision(e *env) {
	if e.cfg.Agent.Provision == "" {
		return
	}
	if a := e.cfg.Agent; a.Engine == "kubernetes" && a.JoinSecret != "" {
		forgetJoinSecret(e)
		return
	}
	if e.envFile == "" {
		e.log.Warn("joined the team: remove DISPLACER_AGENT_PROVISION from this agent's environment, it's spent")
		return
	}
	file, err := config.ReadEnvFile(e.envFile)
	if err != nil {
		e.log.Warn("joined the team, but couldn't read the env file to remove the spent DISPLACER_AGENT_PROVISION", "file", e.envFile, "err", err)
		return
	}
	if _, ok := file["DISPLACER_AGENT_PROVISION"]; !ok {
		return
	}
	if err := config.WriteEnvFile(e.envFile, map[string]string{"DISPLACER_AGENT_PROVISION": ""}); err != nil {
		e.log.Warn("joined the team, but couldn't remove the spent DISPLACER_AGENT_PROVISION from the env file", "file", e.envFile, "err", err)
		return
	}
	e.log.Info("joined the team: removed the spent join credential from the env file", "file", e.envFile)
}

// machineEffects is what a revocation does here: the runtime purges and
// cuts streams, and the mesh closes the device's sessions.
type machineEffects struct {
	rt *node.Runtime
	m  *mesh.Mesh
}

// Purge removes everything of owner's on this machine.
func (x machineEffects) Purge(ctx context.Context, owner string) (node.Purged, error) {
	return x.rt.Purge(ctx, owner)
}

// Disconnect cuts the streams and closes the sessions of the device whose
// certificate fingerprint is fp.
func (x machineEffects) Disconnect(fp string) {
	x.rt.Disconnect(fp)
	x.m.Disconnect(fp)
}

// controlCaller reaches the control plane the machine enrolled through.
func controlCaller(m *mesh.Mesh, mach *machine.Machine) machine.ControlFunc {
	return func(ctx context.Context) (control.Caller, error) {
		ci, ok := mach.Control()
		if !ok {
			return nil, errors.New("no control plane")
		}
		return m.Session(ctx, ci.Name)
	}
}

// enrollMachine, with --join (or a request a restart left waiting),
// enrolls the machine through a control plane, waiting for an admin.
func enrollMachine(ctx context.Context, o agentOpts, mach *machine.Machine, m *mesh.Mesh, id *tunnel.Identity, hubUp <-chan struct{}) error {
	team, ci, waiting := mach.Pending()
	switch {
	case o.join != "":
		var err error
		if ci, err = resolveControl(ctx, o, id); err != nil {
			return err
		}
		team = o.team
	case !waiting:
		return nil
	}
	if err := linkControl(ctx, m, ci, hubUp); err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, controlWait)
	c, err := m.WaitPeer(wctx, ci.Name)
	cancel()
	if err != nil {
		return fmt.Errorf("control plane %s: %w", ci.Name, err)
	}
	return mach.Join(ctx, c, machine.JoinOptions{Team: team, Code: o.join, Control: ci,
		Words: func(w []string) {
			fmt.Printf("asked to join team %s through control plane %s; waiting for an admin to approve\n", team, ci.Name)
			fmt.Printf("\nthe admin's screen must show these words for this machine:\n\n    %s\n\n", strings.Join(w, " "))
		}})
}

// resolveControl is how to reach the control plane --control names. A
// host:port is dialed once to learn its node name.
func resolveControl(ctx context.Context, o agentOpts, id *tunnel.Identity) (machine.ControlInfo, error) {
	if name, ok := strings.CutPrefix(o.control, "hub:"); ok {
		return machine.ControlInfo{Name: name, Fingerprint: o.controlFP, Hub: true}, nil
	}
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	p, err := tunnel.DialTCP(dctx, o.control, tunnel.ClientConfig{Identity: id, Fingerprint: o.controlFP, Node: o.name})
	if err != nil {
		return machine.ControlInfo{}, fmt.Errorf("control plane %s: %w", o.control, err)
	}
	_ = p.Close()
	return machine.ControlInfo{Name: p.Name, Fingerprint: o.controlFP, Addr: o.control}, nil
}

// linkControl keeps a link to the control plane: only its control RPCs
// reach this machine over it (mesh.KindControl). Through a hub, it waits
// for the hub's link first.
func linkControl(ctx context.Context, m *mesh.Mesh, ci machine.ControlInfo, hubUp <-chan struct{}) error {
	spec := mesh.LinkSpec{Name: ci.Name, Kind: mesh.KindControl, Fingerprint: ci.Fingerprint, Dial: true}
	if ci.Hub {
		select {
		case <-hubUp:
		case <-ctx.Done():
			return ctx.Err()
		}
		hub := m.Hub()
		if hub == "" {
			return errors.New("the control plane is reached through the hub, and this agent hasn't joined one")
		}
		spec.Relays = []string{hub}
	} else {
		spec.Addrs = []string{ci.Addr}
	}
	m.AddLink(spec)
	return nil
}

// printMachine says who this agent is and, when it is in no team yet, how
// to add it.
func printMachine(o agentOpts, id *tunnel.Identity, mach *machine.Machine) {
	fmt.Printf("machine %s\ncertificate fingerprint %s\n\n", o.name, id.Fingerprint)
	if team := mach.Team(); team != "" {
		fmt.Printf("in team %s (%s)\n\n", mach.TeamName(), team)
		return
	}
	if until, ok := mach.Provisioned(); ok {
		fmt.Printf("not in a team yet. It joins with the credential `displacer machine new %s` made,\n"+
			"once that laptop reaches it through the hub. The credential works until %s.\n\n",
			o.name, until.Local().Format("Jan 2 15:04 MST"))
		return
	}
	code := mach.JoinCode()
	if code == "" {
		return
	}
	fmt.Println("not in a team yet. Add it from an admin's laptop with:")
	fmt.Println()
	if o.listen != "" {
		host, port, _ := net.SplitHostPort(o.listen)
		if host == "" {
			host = "<this-host>"
		}
		fmt.Printf("    displacer machine add %s %s:%s %s\n", o.name, host, port, code)
	}
	if o.hub != "" {
		fmt.Printf("    displacer machine add %s hub:%s %s\n", o.name, o.name, code)
	}
	fmt.Printf("\nand check the laptop shows these words:\n\n    %s\n\n", strings.Join(mach.Words(), " "))
	fmt.Println("The code works once, and only until this agent restarts.")
	fmt.Println()
}

// forgetJoinSecret is forgetProvision on Kubernetes: the credential came
// from a Secret, and goes from it.
func forgetJoinSecret(e *env) {
	a := e.cfg.Agent
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	o := kube.Options{Kubeconfig: a.Kubeconfig, Namespace: a.Namespace}
	if err := kube.ForgetSecretKey(ctx, o, a.JoinSecret, "DISPLACER_AGENT_PROVISION"); err != nil {
		e.log.Warn("joined the team, but couldn't remove the spent DISPLACER_AGENT_PROVISION from its Secret",
			"secret", a.JoinSecret, "err", err)
		return
	}
	e.log.Info("joined the team: removed the spent join credential from its Secret", "secret", a.JoinSecret)
}
