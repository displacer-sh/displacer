package mcp

import (
	"strings"
	"testing"
)

func TestTailBuffer_Writes_KeepsTheEnd(t *testing.T) {
	b := tailBuffer{max: 5}
	for _, w := range []string{"abc", "defg", "h"} {
		_, _ = b.Write([]byte(w))
	}
	if b.String() != "defgh" || b.cut != 3 {
		t.Errorf("kept %q, cut %d; want defgh, 3", b.String(), b.cut)
	}
}

func TestFormatRun_Outputs_ExitThenEachStream(t *testing.T) {
	tests := []struct {
		name           string
		code           int
		stdout, stderr string
		cutOut, cutErr int
		want           string
	}{
		{"both streams", 1, "FAIL x\n", "warn", 0, 0, "exit status 1\n\nstdout:\nFAIL x\n\nstderr:\nwarn\n"},
		{"nothing printed", 0, "", "", 0, 0, "exit status 0\n"},
		{"stdout cut", 0, "end\n", "", 40, 0, "exit status 0\n\nstdout (the first 40 bytes left out):\nend\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatRun(tt.code, tt.stdout, tt.stderr, tt.cutOut, tt.cutErr)
			if got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
			if !strings.HasPrefix(got, "exit status") {
				t.Error("doesn't start with the exit status")
			}
		})
	}
}
