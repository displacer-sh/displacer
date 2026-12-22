package wire

// OpSource keeps a service's synced source (feature syncedSource): a
// volume on the node holding a copy of a directory in the laptop's
// checkout, which the service mounts where the compose file bind-mounts
// that directory. Header.Params is SourceParams, and its Action says what
// the stream does:
//
//   - SourcePut: the body is a framed tar archive of files to write, each
//     with its mode and modification time, then Delete is removed. The
//     reply is SourcePut's SourceWritten.
//   - SourceList: the reply body is framed SourceEntry lines, one per file
//     in the volume, then an empty Response.
//   - SourceGet: the reply body is a framed tar archive of Paths, then an
//     empty Response.
//
// The node writes files as the owner of the volume's top directory, which
// it gives the service's user as the service starts, so the service can
// write to its own source as it could through a bind mount.
const OpSource = "source"

// SourceParams is one OpSource stream.
type SourceParams struct {
	Project string `json:"project"`
	Owner   string `json:"owner,omitempty"`
	// Volume is the source's volume, by the owner's own name for it.
	Volume string `json:"volume"`
	Action string `json:"action"` // SourcePut, SourceList or SourceGet
	// Delete is the paths SourcePut removes, after it writes the archive.
	Delete []string `json:"delete,omitempty"`
	// Paths is the files SourceGet sends.
	Paths []string `json:"paths,omitempty"`
	// Skip is directory names SourceList leaves out wherever they are:
	// dependencies and .git, which are never synced.
	Skip []string `json:"skip,omitempty"`
}

// OpSource actions.
const (
	SourcePut  = "put"
	SourceList = "list"
	SourceGet  = "get"
)

// SourceEntry is one file in a source's volume (SourceList): a regular
// file or a symlink. Paths are slash-separated and relative to the
// volume's top.
type SourceEntry struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"` // Unix nanoseconds
	Mode  uint32 `json:"mode"`  // permission bits, and ModeSymlink for a link
	Link  string `json:"link,omitempty"`
}

// ModeSymlink marks a SourceEntry that is a symlink, in its Mode.
const ModeSymlink = 1 << 31

// SourceWritten is SourcePut's reply.
type SourceWritten struct {
	Files   int   `json:"files"`
	Bytes   int64 `json:"bytes"`
	Deleted int   `json:"deleted"`
}
