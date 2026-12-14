package cli

import (
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/wire"
)

func TestParseSince_Forms_WithinOrSince(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		in         string
		wantWithin time.Duration
		wantSince  time.Time
		wantErr    bool
	}{
		{"", 0, time.Time{}, false},
		{"30m", 30 * time.Minute, time.Time{}, false},
		{"2d", 48 * time.Hour, time.Time{}, false},
		{"2026-12-14 09:30", 0, time.Date(2026, 12, 14, 9, 30, 0, 0, time.UTC), false},
		{"2026-12-14T09:30:00+01:00", 0, time.Date(2026, 12, 14, 8, 30, 0, 0, time.UTC), false},
		{"2026-12-13", 0, time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC), false},
		{"-5m", 0, time.Time{}, true},
		{"yesterday", 0, time.Time{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			var in daemon.MachineLogsRequest
			err := parseSince(tt.in, now, &in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if in.Within != tt.wantWithin || !in.Since.Equal(tt.wantSince) {
				t.Fatalf("within %v since %v", in.Within, in.Since)
			}
		})
	}
}

func TestPrintLogRecord_Records_OneLine(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 14, 10, 2, 3, 0, time.UTC)
	tests := []struct {
		name string
		r    wire.LogRecord
		want string
	}{
		{"attrs", wire.LogRecord{Time: at, Level: "INFO", Msg: "link up",
			Attrs: []wire.LogAttr{{Key: "node", Value: "pg"}, {Key: "err", Value: "no route"}, {Key: "via", Value: ""}}},
			"2026-12-14 10:02:03 INFO  link up node=pg err=\"no route\" via=\"\"\n"},
		{"dropped", wire.LogRecord{Time: at, Dropped: 3}, "2026-12-14 10:02:03 ----- 3 lines left out: this stream fell behind the log\n"},
		{"end of the backlog", wire.LogRecord{End: true}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			if err := printLogRecord(&b, tt.r, time.UTC); err != nil {
				t.Fatal(err)
			}
			if b.String() != tt.want {
				t.Fatalf("got %q, want %q", b.String(), tt.want)
			}
		})
	}
}
