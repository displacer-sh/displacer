package s3

import "displacer.sh/displacer/internal/datastore"

// SeaweedFS is SeaweedFS's S3 gateway, as `weed mini` or `weed server
// -s3` runs it. With no identities configured it takes anonymous calls.
type SeaweedFS struct{ names }

// Info implements datastore.Engine.
func (SeaweedFS) Info() datastore.Info {
	return info("seaweedfs", "SeaweedFS", 8333, "chrislusf/seaweedfs")
}

// Defaults reads the admin key `weed` takes from AWS_ACCESS_KEY_ID and
// AWS_SECRET_ACCESS_KEY, none for anonymous, and the bucket from
// S3_BUCKET, which `weed mini` creates, or BucketEnv.
func (SeaweedFS) Defaults(server, clients datastore.Env) datastore.Config {
	return defaults(server, clients, nil,
		[]string{"AWS_ACCESS_KEY_ID", "AWS_ACCESS_KEY"},
		[]string{"AWS_SECRET_ACCESS_KEY", "AWS_SECRET_KEY"})
}

// Admin uses the S3 gateway on the server's port.
func (w SeaweedFS) Admin(s datastore.Server) datastore.Admin {
	return admin{s: s, port: portOf(s, w), b: plain{}}
}
