package s3

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/datastoretest"
)

// s3Rewrites are how apps name the bucket "app" in a URL, and the
// worktree's bucket they become.
var s3Rewrites = []datastoretest.Rewrite{
	{In: "s3://app/uploads/a.png", Want: "s3://app--feat-x/uploads/a.png"},
	{In: "s3://app", Want: "s3://app--feat-x"},
	{In: "s3a://app/warehouse/t1/", Want: "s3a://app--feat-x/warehouse/t1/"},
}

func TestMinIO_Conformance(t *testing.T) {
	t.Parallel()
	conformance(t, MinIO{}, datastoretest.Case{
		Image: "bitnamilegacy/minio:2025.7.23-debian-12-r5",
		Env:   []string{"MINIO_ROOT_USER=app", "MINIO_ROOT_PASSWORD=secretpw1", "MINIO_DEFAULT_BUCKETS=app"},
	})
}

func TestMinIO_Chainguard_Conformance(t *testing.T) {
	t.Parallel()
	conformance(t, MinIO{}, datastoretest.Case{
		Image: "cgr.dev/chainguard/minio@sha256:28f164c066f5ed71e8735361910308da83c38782dd239e9a1218f515063a4f9c",
		Env:   []string{"MINIO_ROOT_USER=app", "MINIO_ROOT_PASSWORD=secretpw1", "S3_BUCKET=app"},
		Cmd:   []string{"server", "/tmp/data"},
	})
}

func TestSeaweedFS_Conformance(t *testing.T) {
	t.Parallel()
	conformance(t, SeaweedFS{}, datastoretest.Case{
		Image: "chrislusf/seaweedfs:4.58",
		Env:   []string{"AWS_ACCESS_KEY_ID=app", "AWS_SECRET_ACCESS_KEY=secretpw1", "S3_BUCKET=app"},
	})
}

func TestRustFS_Conformance(t *testing.T) {
	t.Parallel()
	conformance(t, RustFS{}, datastoretest.Case{
		Image: "rustfs/rustfs:1.0.7",
		Env:   []string{"RUSTFS_ACCESS_KEY=app", "RUSTFS_SECRET_KEY=secretpw1", "S3_BUCKET=app"},
	})
}

// garageToml is Garage's config file, which its image doesn't have and
// its environment can't replace. The region isn't us-east-1, so the
// client has to learn it.
const garageToml = `metadata_dir = "/var/lib/garage/meta"
data_dir = "/var/lib/garage/data"
db_engine = "sqlite"
replication_factor = 1
rpc_bind_addr = "[::]:3901"
rpc_public_addr = "127.0.0.1:3901"
rpc_secret = "646973706c616365722d6461746173746f72652d746573742d7270632d736563"

[s3_api]
s3_region = "garage"
api_bind_addr = "[::]:3900"
`

func TestGarage_Conformance(t *testing.T) {
	t.Parallel()
	conformance(t, Garage{}, datastoretest.Case{
		Image: "dxflrs/garage:v2.6.0",
		Env: []string{
			"GARAGE_DEFAULT_ACCESS_KEY=GK0123456789abcdef0123456789abcdef",
			"GARAGE_DEFAULT_SECRET_KEY=" + strings.Repeat("5ec7e7", 10) + "abcd",
			"GARAGE_DEFAULT_BUCKET=app",
		},
		Cmd:   []string{"/garage", "server", "--single-node", "--default-bucket"},
		Files: map[string]string{"/etc/garage.toml": garageToml},
	})
}

// conformance runs c against e, seeding a marker object through the S3
// API on the engine's port.
func conformance(t *testing.T, e datastore.Engine, c datastoretest.Case) {
	t.Helper()
	port := e.Info().Port
	c.Engine, c.Port, c.Rewrites = e, port, s3Rewrites
	c.Seed = func(ctx context.Context, s datastore.Server, name string) error {
		cl, bs, err := connect(ctx, s, port)
		if err != nil {
			return err
		}
		if !slices.Contains(bs, name) {
			if err := (plain{}).make(ctx, cl, name); err != nil {
				return err
			}
		}
		for _, key := range []string{"marker", "nested/deep/marker.txt"} {
			if _, err := cl.PutObject(ctx, name, key, strings.NewReader("seeded"), 6, minio.PutObjectOptions{}); err != nil {
				return err
			}
		}
		return nil
	}
	c.Seen = func(ctx context.Context, s datastore.Server, name string) (bool, error) {
		cl, _, err := connect(ctx, s, port)
		if err != nil {
			return false, err
		}
		_, err = cl.StatObject(ctx, name, "nested/deep/marker.txt", minio.StatObjectOptions{})
		if code(err) == "NoSuchKey" {
			return false, nil
		}
		return err == nil, err
	}
	datastoretest.Run(t, c)
}
