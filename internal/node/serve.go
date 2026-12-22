package node

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"

	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// Handler serves streams a peer opens against this runtime. A stream from
// a person's device is asked about first (Options.Authorize), and every
// stream is kept in the book of open ones until it ends (streams.go).
func (r *Runtime) Handler() tunnel.Handler {
	return func(peer *tunnel.Peer, h wire.Header, c net.Conn) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		person := r.personOf(peer)
		done := r.streams.add(peer, peer.Fingerprint, person, c, cancel)
		defer done()
		if person != "" {
			ctx = withCaller(ctx, caller{peer: peer, owner: person})
		}
		if err := r.authorizeStream(ctx, h); err != nil {
			tunnel.Reply(c, nil, err)
			_ = c.Close()
			return
		}
		r.serve(ctx, peer, person, h, c)
	}
}

// serve answers one stream. person is whose device it came from, or "" for
// another machine's, which names the owner in h. An update replies before
// the node restarts, so it writes its own reply. On an owned runtime only
// a controller may move a person's databases, never another machine.
func (r *Runtime) serve(ctx context.Context, peer *tunnel.Peer, person string, h wire.Header, c net.Conn) {
	owner := cmpStr(person, h.Owner)
	switch h.Op {
	case wire.OpDial:
		up, err := r.DialService(wire.WithReplica(ctx, h.Replica), r.scope(owner, h.Project), h.Service, h.Port)
		if err != nil {
			_ = wire.WriteJSONLine(c, wire.Response{Error: err.Error()})
			_ = c.Close()
			return
		}
		if err := wire.WriteJSONLine(c, wire.Response{}); err != nil {
			_ = c.Close()
			_ = up.Close()
			return
		}
		tunnel.Pipe(c, up)

	case wire.OpRPC:
		if h.Method == wire.MUpdate {
			r.serveUpdate(ctx, person, h, c)
			return
		}
		defer func() { _ = c.Close() }()
		res, err := r.rpc(ctx, owner, h.Method, h.Params)
		tunnel.Reply(c, res, err)

	case wire.OpBuild:
		defer func() { _ = c.Close() }()
		var p wire.BuildParams
		err := json.Unmarshal(h.Params, &p)
		if err == nil {
			p.Tag = r.scopeImage(owner, p.Tag)
			r.opts.Log.Info("building", "image", p.Tag, "for", peer.Name)
			// Hide Close: net/http closes request bodies, which would
			// close the stream before we can write the reply.
			err = r.Build(ctx, struct{ io.Reader }{c}, p)
		}
		tunnel.Reply(c, nil, err)

	case wire.OpVolumeIn:
		defer func() { _ = c.Close() }()
		var p wire.VolumeParams
		var res wire.VolumeCopied
		err := json.Unmarshal(h.Params, &p)
		if err == nil {
			o := cmpStr(person, p.Owner)
			p.Volume = r.scopeVolume(o, p.Project, p.Volume)
			p.Project, p.Owner = r.scope(o, p.Project), ""
			// Hide Close, as for builds: the reply comes after the body.
			res, err = r.ReceiveVolume(ctx, peer.Name, p, struct{ io.Reader }{c})
		}
		tunnel.Reply(c, res, err)

	case wire.OpAgentLogs:
		r.serveAgentLogs(ctx, person, h, c)

	case wire.OpBench:
		r.serveBench(h, c)

	case wire.OpRun:
		r.serveRun(ctx, owner, h, c)

	case wire.OpSource:
		r.serveSource(ctx, owner, h, c)

	case wire.OpDBOut, wire.OpDBIn:
		if r.opts.Owned && person == "" {
			tunnel.Reply(c, nil, fmt.Errorf("%s: only a controller may ask", h.Op))
			_ = c.Close()
			return
		}
		r.serveDB(ctx, owner, h, c)

	default:
		tunnel.Reply(c, nil, fmt.Errorf("unknown op %q", h.Op))
		_ = c.Close()
	}
}

// authorizeStream asks whether the person behind ctx may open stream h.
// RPC methods go by rpcCapability. Reaching a service's port needs
// policy.Ports, and builds and moving data need policy.Run. The agent's
// own log names projects and addresses, so only admins may read it. A
// bench uses the machine's bandwidth, as running services does. Running a
// command in a service needs policy.Exec, as an exec does. Ops
// unknown here are refused by serve anyway.
func (r *Runtime) authorizeStream(ctx context.Context, h wire.Header) error {
	switch h.Op {
	case wire.OpDial:
		return r.allowOn(ctx, policy.Ports, h.Op, h.Project, h.Service)
	case wire.OpRPC:
		return r.authorizeRPC(ctx, h.Method, h.Params)
	case wire.OpBuild, wire.OpVolumeIn, wire.OpDBOut, wire.OpDBIn, wire.OpSource:
		return r.allowParams(ctx, policy.Run, h.Op, h.Params, false)
	case wire.OpAgentLogs:
		return r.allow(ctx, AdminOnly, h.Op, "", "", "")
	case wire.OpBench:
		return r.allow(ctx, policy.Run, h.Op, "", "", "")
	case wire.OpRun:
		return r.allowParams(ctx, policy.Exec, h.Op, h.Params, true)
	}
	return nil
}

// rpc runs a method for owner. Every project it names is taken as the
// owner's.
func (r *Runtime) rpc(ctx context.Context, owner, method string, params json.RawMessage) (any, error) {
	switch method {
	case wire.MRunService:
		var s wire.ServiceSpec
		if err := json.Unmarshal(params, &s); err != nil {
			return nil, err
		}
		if s.Pull {
			if err := r.checkPull(s.Image); err != nil {
				return nil, err
			}
		}
		r.scopeService(owner, &s)
		if _, ok := r.boundBase(s.Project, s.Service); ok {
			return nil, fmt.Errorf("%s is team's base here: leave it first (displacer team own)", s.Service)
		}
		r.opts.Log.Info("run service", "project", s.Project, "service", s.Service, "image", s.Image)
		return nil, r.RunService(ctx, s)
	case wire.MRunProxy:
		var p wire.ProxySpec
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		if p.TargetProject == "" {
			p.TargetProject = p.Project
		}
		p.Project, p.TargetProject = r.scope(owner, p.Project), r.scope(owner, p.TargetProject)
		r.opts.Log.Info("run proxy", "project", p.Project, "service", p.Service, "target", p.Target)
		return nil, r.RunProxy(ctx, p)
	case wire.MExec:
		var p wire.ExecParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		p.Project = r.scope(owner, p.Project)
		if len(p.Cmd) == 0 {
			return nil, fmt.Errorf("exec: no command")
		}
		r.opts.Log.Info("exec", "project", p.Project, "service", p.Service, "cmd", p.Cmd[0])
		return r.Exec(ctx, p)
	case wire.MStats:
		return r.statsFor(ctx, owner)
	case wire.MForgetBuilds:
		var p wire.ForgetBuilds
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		return r.ForgetBuilds(ctx, owner, p)
	case wire.MCaps:
		return r.Caps(), nil
	case wire.MHostPorts:
		var p wire.HostPortsParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		p.Project = r.scope(owner, p.Project)
		return r.HostPorts(ctx, p)
	case wire.MTeamInfo, wire.MUseShared, wire.MSharedDatabase, wire.MTeamBase:
		return r.teamRPC(ctx, owner, method, params)
	case wire.MWarmImage:
		var p wire.ImageParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		if err := r.checkPull(p.Image); err != nil {
			return nil, err
		}
		return r.WarmImageFor(ctx, owner, p.Image)
	case wire.MVolumes, wire.MVolumeExpect, wire.MVolumeSend, wire.MRemoveVolume, wire.MEnsureImage, wire.MRenameVolume:
		return r.volumeRPC(ctx, owner, method, params)
	}
	var ref wire.Ref
	if err := json.Unmarshal(params, &ref); err != nil {
		return nil, err
	}
	ref.Project = r.scope(owner, ref.Project)
	switch method {
	case wire.MRemoveService:
		return nil, r.RemoveService(ctx, ref)
	case wire.MWaitService:
		return nil, r.WaitService(ctx, ref)
	case wire.MRemoveProxy:
		return nil, r.RemoveProxy(ctx, ref)
	case wire.MStatus:
		return r.Status(ctx, ref.Project)
	case wire.MLogs:
		return r.Logs(ctx, ref)
	case wire.MTraffic:
		return r.Traffic(ref.Project), nil
	case wire.MTeardown:
		r.opts.Log.Info("teardown", "project", ref.Project)
		return nil, r.Teardown(ctx, ref.Project)
	}
	return nil, fmt.Errorf("unknown method %q", method)
}

// volumeRPC runs the volume methods for owner. A volume list from an owned
// runtime names its engine with the owner appended: the owner's volumes
// here have other names than on a node sharing this engine, so a move
// must copy them.
func (r *Runtime) volumeRPC(ctx context.Context, owner, method string, params json.RawMessage) (any, error) {
	switch method {
	case wire.MVolumes:
		var p wire.VolumesParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		for i, v := range p.Volumes {
			p.Volumes[i] = r.scopeVolume(owner, p.Project, v)
		}
		p.Project = r.scope(owner, p.Project)
		info, err := r.Volumes(ctx, p)
		for i, v := range info.Volumes {
			info.Volumes[i].Name = r.unscopeVolume(p.Project, v.Name)
		}
		if o, _ := r.unscope(p.Project); o != "" && info.Engine != "" {
			info.Engine += "/" + o
		}
		return info, err
	case wire.MEnsureImage:
		var p wire.ImageParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		if err := r.checkPull(p.Image); err != nil {
			return nil, err
		}
		return nil, r.EnsureImage(ctx, p.Image)
	case wire.MRenameVolume:
		var p wire.VolumeRename
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		p.Volume, p.To = r.scopeVolume(owner, p.Project, p.Volume), r.scopeVolume(owner, p.Project, p.To)
		p.Project = r.scope(owner, p.Project)
		return nil, r.RenameVolume(ctx, p)
	case wire.MRemoveVolume:
		var p wire.VolumeParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		p.Volume = r.scopeVolume(owner, p.Project, p.Volume)
		p.Project = r.scope(owner, p.Project)
		return nil, r.RemoveVolume(ctx, p)
	}
	var t wire.VolumeTransfer
	if err := json.Unmarshal(params, &t); err != nil {
		return nil, err
	}
	t.Volume = r.scopeVolume(owner, t.Project, t.Volume)
	t.Project = r.scope(owner, t.Project)
	if method == wire.MVolumeExpect {
		return nil, r.ExpectVolume(t, nil)
	}
	return r.SendVolume(ctx, t, nil)
}
