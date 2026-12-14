package pgadmin

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

// fakeServer answers psql as a server where db exists (or not) with tables
// (or not), and records what ran and what pg_restore was fed.
func fakeServer(exists, full bool) (Server, *[]string, *string) {
	var ran []string
	var fed string
	s := Server{User: "postgres",
		Exec: func(_ context.Context, cmd []string, _ ...string) (string, error) {
			q := cmd[len(cmd)-1]
			ran = append(ran, q)
			switch {
			case strings.Contains(q, "FROM pg_database WHERE datname") && exists:
				return "1", nil
			case strings.Contains(q, "count(*) FROM pg_class") && full:
				return "3", nil
			case strings.Contains(q, "count(*) FROM pg_class"):
				return "0", nil
			}
			return "", nil
		},
		Stream: func(_ context.Context, cmd []string, _ []string, in io.Reader, _ io.Writer) error {
			ran = append(ran, strings.Join(cmd, " "))
			b, err := io.ReadAll(in)
			fed = string(b)
			return err
		}}
	return s, &ran, &fed
}

func TestReplace_WhatWasThere_KeptOnlyIfItHeldData(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 10, 10, 10, 0, time.UTC)
	tests := []struct {
		name         string
		exists, full bool
		wantKept     string
		want, never  []string
	}{
		{"new", false, false, "", []string{`CREATE DATABASE "app__x" OWNER "dx_x"`}, []string{"RENAME", "DROP"}},
		{"empty: dropped", true, false, "", []string{"pg_terminate_backend", `DROP DATABASE IF EXISTS "app__x"`, "CREATE DATABASE"}, []string{"RENAME"}},
		{"held data: kept aside", true, true, "app__x_kept_20261208_101010",
			[]string{"pg_terminate_backend", `ALTER DATABASE "app__x" RENAME TO "app__x_kept_20261208_101010"`, "CREATE DATABASE"}, []string{"DROP"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ran, fed := fakeServer(tt.exists, tt.full)
			kept, err := s.Replace(context.Background(), "app__x", "dx_x", strings.NewReader("DUMP"), now)
			if err != nil || kept != tt.wantKept {
				t.Fatalf("kept %q, err %v; want %q", kept, err, tt.wantKept)
			}
			all := strings.Join(*ran, "\n")
			for _, w := range append(tt.want, "pg_restore -U postgres --no-owner --no-acl --exit-on-error --role=dx_x -d app__x") {
				if !strings.Contains(all, w) {
					t.Errorf("missing %q in:\n%s", w, all)
				}
			}
			for _, n := range tt.never {
				if strings.Contains(all, n) {
					t.Errorf("ran %q:\n%s", n, all)
				}
			}
			if *fed != "DUMP" {
				t.Errorf("pg_restore was fed %q", *fed)
			}
		})
	}
}

func TestDump_NoStream_Refused(t *testing.T) {
	t.Parallel()
	if err := (Server{}).Dump(context.Background(), "app", io.Discard); err == nil {
		t.Error("dumped without a stream")
	}
}
