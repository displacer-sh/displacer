package s3

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/minio/minio-go/v7"

	"displacer.sh/displacer/internal/datastore"
)

// Garage is Garage, whose keys see only the buckets they're granted. A
// worktree's bucket is made with the `garage` binary in the server's
// container (its image has no shell, and needs none) and granted to the
// base's key, which the app signs with, so the app reads and writes it
// unchanged.
//
// Garage is set up by its config file, not its environment, so unless it
// runs with `--default-bucket` and GARAGE_DEFAULT_ACCESS_KEY, the compose
// file says which key the app uses:
//
//	x-displacer:
//	  database: {name: app, user: GK…, password: <secret key>}
type Garage struct{ names }

// Info implements datastore.Engine.
func (Garage) Info() datastore.Info {
	return info("garage", "Garage", 3900, "dxflrs/garage")
}

// Defaults reads what `garage server --single-node --default-bucket`
// sets up: GARAGE_DEFAULT_ACCESS_KEY, GARAGE_DEFAULT_SECRET_KEY and
// GARAGE_DEFAULT_BUCKET, or a bucket from BucketEnv.
func (Garage) Defaults(server, clients datastore.Env) datastore.Config {
	return defaults(server, clients, []string{"GARAGE_DEFAULT_BUCKET"},
		[]string{"GARAGE_DEFAULT_ACCESS_KEY"}, []string{"GARAGE_DEFAULT_SECRET_KEY"})
}

// Admin uses the S3 API on the server's port and the garage binary.
func (g Garage) Admin(s datastore.Server) datastore.Admin {
	return admin{s: s, port: portOf(s, g), b: garageBuckets{s}}
}

// garageBuckets makes and removes buckets with the garage CLI.
type garageBuckets struct{ s datastore.Server }

func (g garageBuckets) make(ctx context.Context, _ *minio.Client, name string) error {
	if g.s.User == "" {
		return errors.New("garage: x-displacer.database needs user and password, the access key the app uses")
	}
	if _, err := g.garage(ctx, "bucket", "create", name); err != nil && !strings.Contains(err.Error(), "already exists") {
		return err
	}
	_, err := g.garage(ctx, "bucket", "allow", "--read", "--write", "--owner", name, "--key", g.s.User)
	return err
}

func (g garageBuckets) remove(ctx context.Context, _ *minio.Client, name string) error {
	_, err := g.garage(ctx, "bucket", "delete", "--yes", name)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "not found") {
		return nil
	}
	return err
}

// garage runs the garage CLI: /garage in Garage's image, else garage on
// the PATH of an image that copied it.
func (g garageBuckets) garage(ctx context.Context, args ...string) (string, error) {
	out, err := g.s.Exec(ctx, append([]string{"/garage"}, args...))
	if err != nil && missing(err) {
		out, err = g.s.Exec(ctx, append([]string{"garage"}, args...))
	}
	if err != nil {
		return "", fmt.Errorf("garage %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

// missing reports whether err says an exec's binary isn't there.
func missing(err error) bool {
	s := err.Error()
	return strings.Contains(s, "no such file or directory") || strings.Contains(s, "executable file not found")
}
