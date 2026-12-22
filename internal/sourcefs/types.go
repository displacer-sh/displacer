package sourcefs

// sourcefs needs only the standard library, so the helper image builds it
// from a few directories. Its output is the wire's: Entry is
// wire.SourceEntry and Written is wire.SourceWritten, field for field
// (node's tests hold them to it).

// Entry is one file in a copy: a regular file or a symlink. Paths are
// slash-separated and relative to the copy's top.
type Entry struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"` // Unix nanoseconds
	Mode  uint32 `json:"mode"`  // permission bits, and ModeSymlink for a link
	Link  string `json:"link,omitempty"`
}

// ModeSymlink marks an Entry that is a symlink, in its Mode.
const ModeSymlink = 1 << 31

// Written is what put wrote.
type Written struct {
	Files   int   `json:"files"`
	Bytes   int64 `json:"bytes"`
	Deleted int   `json:"deleted"`
}
