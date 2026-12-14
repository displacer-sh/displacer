package cli

import (
	"bytes"
	"testing"
)

func TestNewTable_HeaderOrNone_NoBlankFirstRow(t *testing.T) {
	tests := []struct {
		name   string
		header []any
		want   string
	}{
		{"no header", nil, "api  laptop\n"},
		{"a header", []any{"SERVICE", "ON"}, "SERVICE  ON\napi      laptop\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b bytes.Buffer
			tb := newTableTo(&b, tt.header...)
			tb.row("api", "laptop")
			if err := tb.flush(); err != nil {
				t.Fatal(err)
			}
			if b.String() != tt.want {
				t.Errorf("table = %q, want %q", b.String(), tt.want)
			}
		})
	}
}
