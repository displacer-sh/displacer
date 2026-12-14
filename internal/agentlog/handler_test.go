package agentlog

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestHandler_Calls_MaskedInBothPlaces(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		log   func(*slog.Logger)
		attrs map[string]string // what the kept record's attributes must read
		gone  string            // must be in neither output
	}{
		{"a secret's key", func(l *slog.Logger) { l.Info("joined", "hub", "h:7600", "hub_token", "tok-sekrit") },
			map[string]string{"hub": "h:7600", "hub_token": "[redacted]"}, "tok-sekrit"},
		{"an error with a URL", func(l *slog.Logger) {
			l.Warn("update", "err", errors.New(`Get "https://u:pw-sekrit@x.example/m.json": EOF`))
		}, map[string]string{"err": `Get "https://REDACTED@x.example/m.json": EOF`}, "pw-sekrit"},
		{"a group", func(l *slog.Logger) {
			l.Info("db", slog.Group("pg", "user", "dx", "password", "pw-sekrit"))
		}, map[string]string{"pg.user": "dx", "pg.password": "[redacted]"}, "pw-sekrit"},
		{"with attrs and a group", func(l *slog.Logger) {
			l.With("node", "pg", "secret", "s-sekrit").WithGroup("req").Info("x", "id", 7)
		}, map[string]string{"node": "pg", "secret": "[redacted]", "req.id": "7"}, "s-sekrit"},
		{"in the message", func(l *slog.Logger) { l.Info("PGPASSWORD=pw-sekrit leaked") }, nil, "pw-sekrit"},
		{"a map holding a token", func(l *slog.Logger) {
			l.Info("cfg", "opts", map[string]string{"hub": "h:7600", "hub_token": "tok-sekrit"})
		}, nil, "tok-sekrit"},
		{"a struct holding a key", func(l *slog.Logger) {
			l.Info("cfg", "opts", struct {
				Name   string
				APIKey string
			}{"dx", "k-sekrit"})
		}, nil, "k-sekrit"},
		{"a slice of URLs with credentials", func(l *slog.Logger) {
			l.Info("mirrors", "urls", []string{"https://u:pw-sekrit@x.example/"})
		}, nil, "pw-sekrit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			s, _ := Open(Options{})
			tt.log(slog.New(s.Handler(slog.NewTextHandler(&out, nil))))
			got := s.Read(Query{})
			if len(got) != 1 {
				t.Fatalf("kept %d records", len(got))
			}
			kept := map[string]string{}
			for _, a := range got[0].Attrs {
				kept[a.Key] = a.Value
			}
			for k, v := range tt.attrs {
				if kept[k] != v {
					t.Errorf("attr %s = %q, want %q (all: %v)", k, kept[k], v, kept)
				}
			}
			if strings.Contains(out.String(), tt.gone) || strings.Contains(got[0].Msg, tt.gone) {
				t.Errorf("%q leaked: %s / %+v", tt.gone, out.String(), got[0])
			}
		})
	}
}

func TestHandler_Levels_OnlyEnabledKept(t *testing.T) {
	t.Parallel()
	s, _ := Open(Options{})
	l := slog.New(s.Handler(slog.NewTextHandler(&bytes.Buffer{}, &slog.HandlerOptions{Level: slog.LevelInfo})))
	l.Debug("hidden")
	l.Info("shown")
	got := s.Read(Query{})
	if len(got) != 1 || got[0].Msg != "shown" || got[0].Level != "INFO" {
		t.Fatalf("kept %+v", got)
	}
}

func TestClip_Long_Cut(t *testing.T) {
	t.Parallel()
	s, _ := Open(Options{})
	slog.New(s.Handler(slog.NewTextHandler(&bytes.Buffer{}, nil))).Info(strings.Repeat("é", maxValue))
	got := s.Read(Query{})[0].Msg
	if len(got) > maxValue+len("…") || !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "é") {
		t.Fatalf("clipped to %d bytes", len(got))
	}
}
