package node

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestCompress_RoundTrip_SameBytesFewerOnTheWire(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		smaller  bool // what crosses the link is smaller than the data
		encoding string
	}{
		{"compressible", bytes.Repeat([]byte("a page of a database, half empty\x00\x00\x00\x00"), 50_000), true, wire.EncodingZstd},
		{"random", must(io.ReadAll(io.LimitReader(BenchData(), 3<<20))), false, wire.EncodingZstd},
		{"empty", nil, false, wire.EncodingZstd},
		{"not compressed", []byte("plain"), false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var sent io.Reader = bytes.NewReader(tt.data)
			if tt.encoding != "" {
				zc := compress(sent)
				defer func() { _ = zc.Close() }()
				sent = zc
			}
			onWire := must(io.ReadAll(sent))
			r, release, err := decompress(bytes.NewReader(onWire), tt.encoding)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			got := must(io.ReadAll(r))
			if !bytes.Equal(got, tt.data) {
				t.Fatalf("got %d bytes back, want the %d sent", len(got), len(tt.data))
			}
			if tt.smaller && len(onWire)*4 > len(tt.data) {
				t.Fatalf("%d bytes crossed for %d: want a quarter or less", len(onWire), len(tt.data))
			}
		})
	}
}

func TestDecompress_UnknownEncoding_Refused(t *testing.T) {
	if _, _, err := decompress(strings.NewReader("x"), "lz4"); err == nil || !strings.Contains(err.Error(), `"lz4"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestCompress_ClosedEarly_Ends(t *testing.T) {
	zc := compress(BenchData()) // never ends by itself
	if _, err := io.ReadFull(zc, make([]byte, 1<<16)); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = zc.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close didn't stop the compressor")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
