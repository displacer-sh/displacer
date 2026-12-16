// Package s3 is the engines for S3-compatible object stores: MinIO, Garage,
// SeaweedFS and RustFS. A worktree gets a bucket, "<base>--<instance>", on
// the base's server.
//
// # Options
//
// None. The region a server signs for comes from its environment
// (MINIO_REGION, RUSTFS_REGION), or is learned from the server's first
// answer, as when Garage's config file sets it.
//
// All of them share one S3 client (minio-go, which speaks plain S3 to any of
// them) over [datastore.Server.Dial], so no port is published and no image
// needs a shell. Listing, creating, copying and emptying buckets is the same
// code for every server; only how a bucket is made and removed differs
// (Garage grants its key access through its own CLI).
//
// # The base bucket
//
// No image here makes a bucket from its environment by default, so the
// compose file names the base's bucket. x-displacer.database.name is the
// plain way. Without it, Defaults reads the server's own variables that make
// one (bitnami MinIO's MINIO_DEFAULT_BUCKETS, Garage's GARAGE_DEFAULT_BUCKET,
// SeaweedFS's S3_BUCKET), then the variables apps read a bucket from
// ([BucketEnv]) if the server's service sets one. The first name of a
// comma-separated list is the base. If the base bucket doesn't exist yet
// when a worktree copies it, the worktree's starts empty.
//
// # Copies
//
// A copy is a server-side CopyObject per object of the base's current
// versions, listed page by page, so no data crosses displacer's links. S3
// has no snapshot: an object written while the copy runs may or may not be
// in it, and nothing is locked.
//
// # MinIO
//
// MinIO stopped publishing its community images in October 2025, and its
// open-source server has been in maintenance mode since December 2025:
// minio/minio and quay.io/minio/minio are gone, and Bitnami's moved to
// bitnamilegacy/minio. Projects still run images they pinned or pulled
// before, and the MinIO-compatible images that remain (bitnamilegacy,
// Chainguard's cgr.dev/chainguard/minio), so the engine keeps every name.
package s3

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/datastore"
)

// BucketEnv are the variables apps commonly name their bucket in. In a
// worktree's forked services each that names the base's bucket names the
// worktree's.
var BucketEnv = []string{"S3_BUCKET", "AWS_BUCKET", "AWS_S3_BUCKET", "BUCKET", "BUCKET_NAME", "MINIO_BUCKET"}

// maxBucket is S3's longest bucket name.
const maxBucket = 63

// schemes are the URL schemes whose host is a bucket: s3://bucket/key,
// and Hadoop's s3a:// and s3n://.
var schemes = []string{"s3", "s3a", "s3n"}

// names is what every S3 engine does with bucket names, embedded in each.
type names struct{}

// OverlayName is "<base>--<instance>": lowercase letters, digits and
// hyphens, at most 63 bytes. An instance that would start or end its part
// with a hyphen, which S3 forbids at the end and Owns at the start, has
// them trimmed and a hash of itself added, so it stays unique.
func (names) OverlayName(base, instance string) string {
	part := datastore.Safe(instance, "-")
	if t := strings.Trim(part, "-"); t != part {
		sum := sha256.Sum256([]byte(instance))
		if t != "" {
			t += "-"
		}
		part = t + hex.EncodeToString(sum[:])[:8]
	}
	return datastore.Joined(base, part, "-", maxBucket)
}

// Owns reports whether name is a worktree's bucket of base: never base
// itself or one a move kept aside.
func (names) Owns(base, name string) bool {
	return !strings.HasSuffix(name, "-") && datastore.OwnsJoined(base, name, "-", maxBucket)
}

// Rewrite points an s3://bucket/key URL (or s3a://, s3n://) at bucket to.
func (names) Rewrite(value, from, to string) (string, bool) {
	u, err := url.Parse(value)
	if err != nil || !slices.Contains(schemes, strings.ToLower(u.Scheme)) || u.Host != from {
		return value, false
	}
	u.Host = to
	return u.String(), true
}

// HostEnv is the endpoint the AWS SDKs read, AWS_ENDPOINT_URL_S3, and the
// bucket in S3_BUCKET. The access key is the client's own.
func (names) HostEnv(_ datastore.Config, port int, ref string) []string {
	return []string{
		fmt.Sprintf("AWS_ENDPOINT_URL_S3=http://localhost:%d", port),
		"S3_BUCKET=" + ref,
	}
}

// info is the Info every S3 engine shares, with what's its own filled in.
func info(name, title string, port int, images ...string) datastore.Info {
	return datastore.Info{
		Name: name, Title: title, Kind: datastore.KindObject, Images: images,
		Port: port, Unit: "bucket", Modes: []string{datastore.ModeCopy, datastore.ModeFresh},
		Env: BucketEnv,
	}
}

// defaults is a Config from the first variable of each list that's set in
// the server's environment: the bucket (the first of a comma-separated
// list, without bitnami's ":policy"), the access key and the secret. A
// server that names no bucket gets the one the clients' BucketEnv name.
func defaults(server, clients datastore.Env, bucket, user, password []string) datastore.Config {
	first := func(env datastore.Env, keys []string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(env(k)); v != "" {
				return v
			}
		}
		return ""
	}
	name := first(server, append(slices.Clone(bucket), BucketEnv...))
	if name == "" && clients != nil {
		name = first(clients, BucketEnv)
	}
	name, _, _ = strings.Cut(name, ",")
	name, _, _ = strings.Cut(strings.TrimSpace(name), ":")
	return datastore.Config{Name: name, User: first(server, user), Password: first(server, password)}
}

// regionEnv are the variables servers read their region from, tried by
// every engine: the error fallback in connect covers a region set in a
// config file.
var regionEnv = []string{"MINIO_REGION", "MINIO_REGION_NAME", "RUSTFS_REGION"}

// portOf is the S3 port clients use on s.
func portOf(s datastore.Server, e datastore.Engine) int {
	if s.Port != 0 {
		return s.Port
	}
	return e.Info().Port
}

// region is the region the server's environment sets, or the default.
func region(s datastore.Server) string {
	for _, k := range regionEnv {
		if v := strings.TrimSpace(s.Env(k)); v != "" {
			return v
		}
	}
	return defaultRegion
}
