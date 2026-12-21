package controller

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

func TestReadRun_Streams_CopiesOutputAndEnds(t *testing.T) {
	line := func(o wire.RunOutput) string { b, _ := json.Marshal(o); return string(b) + "\n" }
	tests := []struct {
		name                string
		stream              string
		wantOut, wantErrOut string
		wantCode            int
		wantErr             string
	}{
		{"output then exit status",
			line(wire.RunOutput{Stdout: []byte("ok\n")}) + line(wire.RunOutput{Stderr: []byte("warn\n")}) + line(wire.RunOutput{Done: true, Exit: 2}),
			"ok\n", "warn\n", 2, ""},
		{"couldn't run", line(wire.RunOutput{Done: true, Error: "api is not running on node box"}), "", "", 0, "api is not running"},
		{"cut before the end", line(wire.RunOutput{Stdout: []byte("partial")}), "partial", "", 0, "dropped before the command ended"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code, err := readRun(strings.NewReader(tt.stream), &out, &errOut)
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if code != tt.wantCode || out.String() != tt.wantOut || errOut.String() != tt.wantErrOut {
				t.Errorf("got %d %q %q, want %d %q %q", code, out.String(), errOut.String(), tt.wantCode, tt.wantOut, tt.wantErrOut)
			}
		})
	}
}
