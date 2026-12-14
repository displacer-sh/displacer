package wire

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestUnframe_WholeOrCut_DataOrUnexpectedEOF(t *testing.T) {
	t.Parallel()
	data := bytes.Repeat([]byte("displacer"), 30000) // several frames
	var framed bytes.Buffer
	if _, err := io.Copy(&framed, Frame(bytes.NewReader(data))); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		in      []byte
		wantErr error
	}{
		{name: "whole", in: framed.Bytes()},
		{name: "end marker missing", in: framed.Bytes()[:framed.Len()-4], wantErr: io.ErrUnexpectedEOF},
		{name: "cut mid frame", in: framed.Bytes()[:framed.Len()/2], wantErr: io.ErrUnexpectedEOF},
		{name: "nothing", in: nil, wantErr: io.ErrUnexpectedEOF},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := io.ReadAll(Unframe(iotest.HalfReader(bytes.NewReader(tt.in))))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && !bytes.Equal(got, data) {
				t.Errorf("got %d bytes, want %d", len(got), len(data))
			}
		})
	}
}

func TestFrame_SourceError_NoEndMarker(t *testing.T) {
	t.Parallel()
	src := io.MultiReader(strings.NewReader("part"), iotest.ErrReader(errors.New("disk gone")))
	var framed bytes.Buffer
	_, err := io.Copy(&framed, Frame(src))
	if err == nil || err.Error() != "disk gone" {
		t.Fatalf("err = %v", err)
	}
	if _, err := io.ReadAll(Unframe(&framed)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("unframe err = %v", err)
	}
}
