package s3

import "displacer.sh/displacer/internal/datastore"

// RustFS is RustFS, a MinIO-compatible server in Rust.
type RustFS struct{ names }

// Info implements datastore.Engine.
func (RustFS) Info() datastore.Info {
	return info("rustfs", "RustFS", 9000, "rustfs/rustfs")
}

// Defaults reads RUSTFS_ACCESS_KEY and RUSTFS_SECRET_KEY, rustfsadmin
// when unset as the server has it, and the bucket from BucketEnv.
func (RustFS) Defaults(server, clients datastore.Env) datastore.Config {
	c := defaults(server, clients, nil, []string{"RUSTFS_ACCESS_KEY"}, []string{"RUSTFS_SECRET_KEY"})
	if c.User == "" && c.Password == "" {
		c.User, c.Password = "rustfsadmin", "rustfsadmin"
	}
	return c
}

// Admin uses the S3 API on the server's port.
func (r RustFS) Admin(s datastore.Server) datastore.Admin {
	return admin{s: s, port: portOf(s, r), b: plain{}}
}
