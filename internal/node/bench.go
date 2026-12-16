package node

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sync"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// serveBench answers wire.OpBench on stream c: it sends the data asked
// for, or reads what the caller sends, then answers with what went and
// the node's UDP buffer. Down, a refusal still ends an (empty) body first,
// so the caller reads it as the Response it is.
func (r *Runtime) serveBench(h wire.Header, c net.Conn) {
	defer func() { _ = c.Close() }()
	p, err := benchParams(h.Params)
	res := wire.BenchResult{}
	if r.opts.UDPBuffer != nil {
		res.UDPBuffer = r.opts.UDPBuffer()
	}
	switch {
	case err != nil:
		if p.Down {
			_, _ = io.Copy(c, wire.Frame(eofReader{}))
		}
	case p.Down:
		data := &counter{r: io.LimitReader(BenchData(), p.Bytes)}
		if _, err := io.Copy(c, wire.Frame(data)); err != nil {
			return // the stream broke: nothing to answer on
		}
		res.Bytes = data.n
	default:
		res.Bytes, err = io.Copy(io.Discard, io.LimitReader(wire.Unframe(c), wire.BenchMax+1))
		if err == nil && res.Bytes > wire.BenchMax {
			err = fmt.Errorf("bench: more than %d bytes", int64(wire.BenchMax))
		}
	}
	tunnel.Reply(c, res, err)
}

// benchParams reads a bench stream's params and checks its size.
func benchParams(raw json.RawMessage) (wire.BenchParams, error) {
	var p wire.BenchParams
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return p, err
		}
	}
	if p.Bytes < 0 || p.Bytes > wire.BenchMax {
		return p, fmt.Errorf("bench: %d bytes: want 0 to %d", p.Bytes, int64(wire.BenchMax))
	}
	return p, nil
}

// counter counts what it reads.
type counter struct {
	r io.Reader
	n int64
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// eofReader is an empty body.
type eofReader struct{}

func (eofReader) Read([]byte) (int, error) { return 0, io.EOF }

// benchBlock is the data a bench sends, repeated: random, so nothing on
// the way can compress it.
var benchBlock = sync.OnceValue(func() []byte {
	b := make([]byte, 1<<20)
	_, _ = rand.Read(b)
	return b
})

// BenchData is an endless reader of bench data.
func BenchData() io.Reader { return benchData{} }

// benchData reads benchBlock over and over.
type benchData struct{}

func (benchData) Read(p []byte) (int, error) {
	return copy(p, benchBlock()), nil
}
