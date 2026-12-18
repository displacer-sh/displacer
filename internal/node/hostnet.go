package node

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// LabelNetworkMode is, on a service's container that runs outside its
// project's network (compose's network_mode host or none), that mode.
const LabelNetworkMode = "io.displacer.networkmode"

// outsideNetwork makes spec run with s's network mode: no scope or names.
// A host-networked one keeps its ports, which it listens on itself on the
// machine's interfaces, and the node reaches it on the machine's loopback
// (engine.Spec.NetworkMode). Its name in the project is the stand-in the
// controller runs beside it. One with no network has no ports.
func outsideNetwork(spec *engine.Spec, s wire.ServiceSpec) {
	spec.NetworkMode = s.NetworkMode
	spec.Scope, spec.Aliases = "", nil
	if s.NetworkMode != engine.NetworkHost {
		spec.Ports = nil
	}
	spec.Labels[LabelNetworkMode] = s.NetworkMode
}

// portTakenWait bounds how long HostPorts waits for each port to answer.
const portTakenWait = 300 * time.Millisecond

// HostPorts reports which of p.Ports something on this machine already
// listens on, for a host-networked service about to move here. What the
// service's own running copy on this engine listens on doesn't count,
// whichever node's name it has: a move stops it before the new one
// starts. A port counts as taken if something answers on the machine's
// loopback or it can't be bound on every interface.
func (r *Runtime) HostPorts(ctx context.Context, p wire.HostPortsParams) (wire.HostPorts, error) {
	own, err := r.ownHostPorts(ctx, p.Project, p.Service)
	if err != nil {
		return wire.HostPorts{}, err
	}
	var out wire.HostPorts
	for _, port := range p.Ports {
		if !own[port] && portTaken(ctx, port) {
			out.Taken = append(out.Taken, port)
		}
	}
	slices.Sort(out.Taken)
	return out, nil
}

// ownHostPorts is the ports the service's running host-networked
// containers on this engine listen on, under any node's name. On an agent
// that keeps owners apart the project carries its owner's prefix, and
// another node on the same engine names it without, or the other way
// round. A container whose listeners can't be read (no shell in its image)
// is taken to hold every port it declares.
func (r *Runtime) ownHostPorts(ctx context.Context, project, service string) (map[int]bool, error) {
	ws, err := r.Engine.List(ctx, LabelService+"="+service, LabelNetworkMode+"="+engine.NetworkHost)
	if err != nil {
		return nil, err
	}
	_, bare := r.unscope(project)
	own := map[int]bool{}
	for _, w := range ws {
		if p := w.Labels[LabelProject]; !w.Running() || p != bare && !strings.HasSuffix(p, "."+bare) {
			continue
		}
		held, ok := r.listening(ctx, w.ID)
		for _, port := range labelPorts(w.Labels) {
			if !ok || held[port] {
				own[port] = true
			}
		}
	}
	return own, nil
}

// listenScript prints, in hex, the TCP ports that processes in the
// container listen on. In the host's network /proc/net/tcp lists every
// socket on the machine; the container's own processes' descriptors say
// which are theirs.
const listenScript = `ins=$(ls -l /proc/[0-9]*/fd 2>/dev/null | sed -n 's/.*socket:\[\([0-9]*\)\].*/\1/p')
cat /proc/net/tcp /proc/net/tcp6 2>/dev/null | while read -r _ local _ st _ _ _ _ _ inode _; do
  [ "$st" = 0A ] || continue
  for i in $ins; do [ "$i" = "$inode" ] && echo "${local##*:}"; done
done
echo ` + scanDone

// scanDone ends listenScript's output once it has read everything.
const scanDone = "scan-done"

// listening is the ports processes in container id listen on; ok is
// false if it can't tell.
func (r *Runtime) listening(ctx context.Context, id string) (ports map[int]bool, ok bool) {
	res, err := r.Engine.Exec(ctx, id, []string{"sh", "-c", listenScript}, nil)
	fields := strings.Fields(res.Stdout)
	if err != nil || len(fields) == 0 || fields[len(fields)-1] != scanDone {
		return nil, false
	}
	ports = map[int]bool{}
	for _, f := range fields[:len(fields)-1] {
		if p, err := strconv.ParseUint(f, 16, 16); err == nil {
			ports[int(p)] = true
		}
	}
	return ports, true
}

// portTaken reports whether something on this machine listens on port.
func portTaken(ctx context.Context, port int) bool {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	dctx, cancel := context.WithTimeout(ctx, portTakenWait)
	defer cancel()
	var d net.Dialer
	if c, err := d.DialContext(dctx, "tcp", addr); err == nil {
		_ = c.Close()
		return true
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("", strconv.Itoa(port)))
	if err != nil {
		return errors.Is(err, syscall.EADDRINUSE)
	}
	_ = ln.Close()
	return false
}
