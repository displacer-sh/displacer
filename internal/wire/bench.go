package wire

// OpBench measures the link to a node (feature bench). BenchParams says
// which way the data goes. Down: the node sends Bytes of data, framed (see
// Frame), then a Response with a BenchResult. Up: the caller sends Bytes of
// data, framed, and the node reads all of it, then answers with a
// BenchResult. Zero bytes either way is one round trip, which times the
// link's latency.
const OpBench = "bench" // BenchParams -> BenchResult

// BenchMax is the most data one bench stream carries.
const BenchMax = 1 << 30

// BenchParams is one bench stream's direction and size.
type BenchParams struct {
	// Down has the node send. Without it the caller sends.
	Down  bool  `json:"down,omitempty"`
	Bytes int64 `json:"bytes,omitempty"`
}

// BenchResult is what the node sent or received.
type BenchResult struct {
	Bytes int64 `json:"bytes,omitempty"`
	// UDPBuffer is the receive buffer the node's hole-punching socket got,
	// as its kernel reports it (Linux reports twice what it grants). 0
	// when it can't tell or hasn't hole punched.
	UDPBuffer int `json:"udpBuffer,omitempty"`
}
