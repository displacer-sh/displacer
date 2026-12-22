package dockerengine

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/sourcefs"
)

var _ engine.SourceHelpers = (*Engine)(nil)

// SourceExec runs args in volume's source helper container, starting one
// from the helper image if none runs. A helper that ended between finding
// it and the exec is started again, once.
func (e *Engine) SourceExec(ctx context.Context, _, volume string, labels map[string]string, args []string, stdin io.Reader, stdout io.Writer) error {
	idle := sourcefs.Args(engine.SourceRoot, "idle", strconv.Itoa(engine.SourceIdleMinutes))
	id, err := e.D.SourceHelper(ctx, volume, e.HelperImage, labels, idle)
	if err != nil {
		return err
	}
	err = e.D.ContainerExecStream(ctx, id, args, nil, stdin, stdout)
	if err != nil && strings.Contains(err.Error(), "is not running") {
		if id, err = e.D.SourceHelper(ctx, volume, e.HelperImage, labels, idle); err == nil {
			err = e.D.ContainerExecStream(ctx, id, args, nil, stdin, stdout)
		}
	}
	return err
}

// OwnSource gives volume's copy to the user a container of image runs as
// with user, before the service's container starts.
func (e *Engine) OwnSource(ctx context.Context, scope, volume string, labels map[string]string, image, user string) error {
	uid, gid, err := e.imageUser(ctx, image, user)
	if err != nil {
		return fmt.Errorf("the user %s runs as: %w", image, err)
	}
	args := sourcefs.Args(engine.SourceRoot, "own", strconv.Itoa(uid), strconv.Itoa(gid))
	return e.SourceExec(ctx, scope, volume, labels, args, nil, io.Discard)
}

// imageUser is the uid and gid a container of image gets with user (the
// image's own when ""), read from its config, /etc/passwd and /etc/group.
func (e *Engine) imageUser(ctx context.Context, image, user string) (int, int, error) {
	if user == "" {
		info, err := e.D.Image(ctx, image)
		if err != nil {
			return 0, 0, err
		}
		user = info.User
	}
	if u, g, _ := strings.Cut(user, ":"); (u == "" || u == "0" || u == "root") && g == "" {
		return 0, 0, nil
	}
	files, err := e.D.ImageFiles(ctx, image, "/etc/passwd", "/etc/group")
	if err != nil {
		return 0, 0, err
	}
	return sourcefs.Resolve(user, string(files[0]), string(files[1]))
}
