package engine

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// VolumeRoot is the directory a volume archive's entries are under
// ("v/..."): VolumeExport writes it and VolumeImport takes it, on every
// engine, so volumes move between engines.
const VolumeRoot = "v"

// ErrArchiveStopped is what a VolumeImport closes its archive pipe with
// when the engine stopped reading early.
var ErrArchiveStopped = errors.New("the engine stopped reading the archive")

// CheckVolumeArchive copies a volume archive entry by entry. It refuses
// entries and hard links outside VolumeRoot, and a stream that ends before
// the archive does.
//
// It drops owners' names and keeps their numbers. A name would be looked
// up in whatever image extracts the archive, and the same name can have
// other numbers there.
func CheckVolumeArchive(tr *tar.Reader, tw *tar.Writer) error {
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return tw.Close()
		}
		if err != nil {
			return fmt.Errorf("volume archive: %w", err)
		}
		if !insideVolume(h.Name) || (h.Typeflag == tar.TypeLink && !insideVolume(h.Linkname)) {
			return fmt.Errorf("volume archive: entry %q is outside the volume", h.Name)
		}
		h.Uname, h.Gname = "", ""
		if err := tw.WriteHeader(h); err != nil {
			return fmt.Errorf("volume archive: %s: %w", h.Name, err)
		}
		if _, err := io.Copy(tw, tr); err != nil {
			return fmt.Errorf("volume archive: %s: %w", h.Name, err)
		}
	}
}

// insideVolume reports whether an archive path stays under VolumeRoot once
// cleaned.
func insideVolume(name string) bool {
	clean := path.Clean("/" + name)
	return clean == "/"+VolumeRoot || strings.HasPrefix(clean, "/"+VolumeRoot+"/")
}

// CountReader counts the bytes read through it.
type CountReader struct {
	// R is the reader it reads from.
	R io.Reader
	// N is how many bytes have been read so far.
	N int64
}

// Read reads from R and adds what it read to N.
func (c *CountReader) Read(p []byte) (int, error) {
	n, err := c.R.Read(p)
	c.N += int64(n)
	return n, err
}
