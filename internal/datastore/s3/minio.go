package s3

import "displacer.sh/displacer/internal/datastore"

// MinIO is MinIO and the images still built from it. Its root user signs
// every call.
type MinIO struct{ names }

// Info implements datastore.Engine.
func (MinIO) Info() datastore.Info {
	return info("minio", "MinIO", 9000, "minio/minio", "bitnami/minio", "bitnamilegacy/minio",
		"chainguard/minio", "minio/minio-ubi")
}

// Defaults reads MINIO_ROOT_USER and MINIO_ROOT_PASSWORD (or the older
// MINIO_ACCESS_KEY and MINIO_SECRET_KEY), minioadmin when unset as the
// server has it, and the bucket from bitnami's MINIO_DEFAULT_BUCKETS or
// BucketEnv. Bitnami's own default user differs: set it.
func (MinIO) Defaults(server, clients datastore.Env) datastore.Config {
	c := defaults(server, clients, []string{"MINIO_DEFAULT_BUCKETS"},
		[]string{"MINIO_ROOT_USER", "MINIO_ACCESS_KEY"},
		[]string{"MINIO_ROOT_PASSWORD", "MINIO_SECRET_KEY"})
	if c.User == "" && c.Password == "" {
		c.User, c.Password = "minioadmin", "minioadmin"
	}
	return c
}

// Admin uses the S3 API on the server's port.
func (m MinIO) Admin(s datastore.Server) datastore.Admin {
	return admin{s: s, port: portOf(s, m), b: plain{}}
}
