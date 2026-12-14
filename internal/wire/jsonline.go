package wire

import (
	"encoding/json"
	"errors"
	"io"
)

// WriteJSONLine writes v as one line.
func WriteJSONLine(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// ReadJSONLine reads one line without buffering past it, so the rest of the
// stream stays intact for raw copying.
func ReadJSONLine(r io.Reader, v any) error {
	var buf []byte
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				break
			}
			buf = append(buf, b[0])
			if len(buf) > 1<<20 {
				return errors.New("header line too long")
			}
		}
		if err != nil {
			if err == io.EOF && len(buf) > 0 {
				break
			}
			return err
		}
	}
	return json.Unmarshal(buf, v)
}
