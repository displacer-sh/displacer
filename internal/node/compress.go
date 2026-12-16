package node

import (
	"fmt"
	"io"
	"sync"

	"github.com/klauspost/compress/zstd"

	"displacer.sh/displacer/internal/wire"
)

// A volume's archive crosses the link compressed when the receiver can
// take it so. Databases' files are mostly half-full pages and compress
// several times over, and a move is as slow as the link: a laptop's upload
// or a hotel's wifi is often the narrowest part of it. Zstandard's default
// level compresses faster than such links carry data, and decompresses
// faster still.

// compressor reads r compressed with Zstandard. Its goroutine stops when
// r ends or Close is called, and Close waits for it.
type compressor struct {
	pr   *io.PipeReader
	done sync.WaitGroup
}

// compress returns r compressed.
func compress(r io.Reader) io.ReadCloser {
	pr, pw := io.Pipe()
	c := &compressor{pr: pr}
	c.done.Go(func() {
		zw, err := zstd.NewWriter(pw, zstd.WithEncoderLevel(zstd.SpeedDefault))
		if err == nil {
			_, err = io.Copy(zw, r)
			if cerr := zw.Close(); err == nil {
				err = cerr
			}
		}
		_ = pw.CloseWithError(err)
	})
	return c
}

func (c *compressor) Read(p []byte) (int, error) { return c.pr.Read(p) }

// Close stops the compressing and waits for it to end.
func (c *compressor) Close() error {
	_ = c.pr.Close()
	c.done.Wait()
	return nil
}

// decompress returns r undone from encoding, and a func that releases
// what decompressing holds.
func decompress(r io.Reader, encoding string) (io.Reader, func(), error) {
	switch encoding {
	case "":
		return r, func() {}, nil
	case wire.EncodingZstd:
		zr, err := zstd.NewReader(r)
		if err != nil {
			return nil, nil, err
		}
		return zr, zr.Close, nil
	}
	return nil, nil, fmt.Errorf("an archive encoded as %q: this displacer can't read it", encoding)
}
