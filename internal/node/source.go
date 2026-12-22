package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/sourcefs"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// serveSource answers an OpSource stream: it writes, lists, sends or owns
// a service's synced source (wire/source.go). owner is whose project it
// is. The node never reaches the copy's files itself: its engine runs
// displacer-source in a helper that mounts the copy (engine.SourceHelpers),
// so an agent needs no more than its engine's API, as an ordinary user or
// in a cluster.
func (r *Runtime) serveSource(ctx context.Context, owner string, h wire.Header, c net.Conn) {
	defer func() { _ = c.Close() }()
	var p wire.SourceParams
	if err := json.Unmarshal(h.Params, &p); err != nil {
		tunnel.Reply(c, nil, err)
		return
	}
	o := cmpStr(owner, p.Owner)
	p.Volume = r.scopeVolume(o, p.Project, p.Volume)
	p.Project = r.scope(o, p.Project)
	sh, err := r.sourceHelpers(p.Project, p.Volume)
	if err != nil {
		tunnel.Reply(c, nil, err)
		return
	}
	src := sourceExec{sh: sh, scope: r.netName(p.Project), volume: p.Volume,
		labels: map[string]string{LabelProject: p.Project, LabelNode: r.Name}}
	switch p.Action {
	case wire.SourcePut:
		// Hide Close, as for builds: the reply comes after the body.
		res, err := src.put(ctx, struct{ io.Reader }{wire.Unframe(c)}, p.Delete)
		tunnel.Reply(c, res, err)
	case wire.SourceList:
		sendFramed(c, func(w io.Writer) error {
			return src.run(ctx, "list", sourcefs.Request{Skip: p.Skip}, nil, w)
		})
	case wire.SourceGet:
		sendFramed(c, func(w io.Writer) error {
			return src.run(ctx, "get", sourcefs.Request{Paths: p.Paths}, nil, w)
		})
	default:
		tunnel.Reply(c, nil, fmt.Errorf("unknown source action %q", p.Action))
	}
}

// sourceHelpers is this node's engine, for project's source volume.
// Only a project's own source volumes may be used: names SourceVolume
// makes.
func (r *Runtime) sourceHelpers(project, volume string) (engine.SourceHelpers, error) {
	if !strings.HasPrefix(volume, "dx_"+project+"_") || !strings.Contains(volume, "_src") {
		return nil, fmt.Errorf("%s isn't a synced source's volume", volume)
	}
	sh, ok := r.Engine.(engine.SourceHelpers)
	if !ok || !r.Engine.Caps().SyncedSource {
		return nil, errors.New("this node's engine can't keep synced source")
	}
	return sh, nil
}

// sourceExec runs displacer-source's actions on one copy.
type sourceExec struct {
	sh            engine.SourceHelpers
	scope, volume string
	labels        map[string]string
}

// run runs action with req as its first line of input and body after it.
func (s sourceExec) run(ctx context.Context, action string, req sourcefs.Request, body io.Reader, out io.Writer) error {
	line, err := json.Marshal(req)
	if err != nil {
		return err
	}
	in := io.Reader(bytes.NewReader(append(line, '\n')))
	if body != nil {
		in = io.MultiReader(in, body)
	}
	return s.sh.SourceExec(ctx, s.scope, s.volume, s.labels, sourcefs.Args(engine.SourceRoot, action), in, out)
}

// put writes a SourcePut's archive into the copy, then removes del.
func (s sourceExec) put(ctx context.Context, archive io.Reader, del []string) (wire.SourceWritten, error) {
	var out bytes.Buffer
	var res wire.SourceWritten
	if err := s.run(ctx, "put", sourcefs.Request{Delete: del}, archive, &out); err != nil {
		return res, err
	}
	// Read the rest, so a sender's frame end isn't left unread.
	if _, err := io.Copy(io.Discard, archive); err != nil {
		return res, err
	}
	err := json.Unmarshal(out.Bytes(), &res)
	return res, err
}

// ownSources gives each copy of s's source to the user s runs as. It runs
// as the service starts, once its image is here (pulled with the service's
// login, or built), so the user can be read from the image. A copy synced
// before then is handed over whole, and later writes keep its owner.
func (r *Runtime) ownSources(ctx context.Context, s wire.ServiceSpec) error {
	for _, v := range s.Sources {
		sh, err := r.sourceHelpers(s.Project, v)
		if err != nil {
			return err
		}
		labels := map[string]string{LabelProject: s.Project, LabelNode: r.Name}
		if err := sh.OwnSource(ctx, r.netName(s.Project), v, labels, s.Image, s.User); err != nil {
			return fmt.Errorf("giving %s's source to the user it runs as: %w", s.Service, err)
		}
	}
	return nil
}

// sendFramed sends what body writes as a framed reply body, then the
// Response that says whether it was all there.
func sendFramed(c net.Conn, body func(io.Writer) error) {
	pr, pw := io.Pipe()
	sent := make(chan error, 1)
	go func() {
		_, err := io.Copy(c, wire.Frame(pr))
		_ = pr.CloseWithError(err)
		sent <- err
	}()
	err := body(pw)
	_ = pw.Close()
	if serr := <-sent; serr != nil {
		return
	}
	tunnel.Reply(c, nil, err)
}
