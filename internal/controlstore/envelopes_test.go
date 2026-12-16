package controlstore

import (
	"context"
	"errors"
	"testing"

	"displacer.sh/displacer/internal/controlstore/storetest"
)

func TestPutEnvelope_ByVersion_OnlyNewerTaken(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		tests := []struct {
			name    string
			env     string
			version uint64
			wantErr error
		}{
			{"newer", "dev", 6, nil},
			{"skip ahead", "dev", 100, nil},
			{"same", "dev", 5, ErrStaleVersion},
			{"older", "dev", 4, ErrStaleVersion},
			{"zero", "dev", 0, ErrInvalid},
			{"other env starts anywhere", "prod", 1, nil},
			{"empty env", "", 1, ErrInvalid},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				s, _ := openTest(t, b)
				ctx := context.Background()
				if err := s.PutEnvelope(ctx, "t", "dev", 5, []byte("v5")); err != nil {
					t.Fatal(err)
				}
				err := s.PutEnvelope(ctx, "t", tt.env, tt.version, []byte("new"))
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("err = %v, want %v", err, tt.wantErr)
				}
			})
		}
	})
}

func TestEnvelope_SeveralVersions_ReturnsLatest(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		s, _ := openTest(t, b)
		ctx := context.Background()
		if _, err := s.Envelope(ctx, "t", "dev"); !errors.Is(err, ErrNotFound) {
			t.Errorf("missing: %v", err)
		}
		for _, v := range []uint64{1, 2, 7} {
			if err := s.PutEnvelope(ctx, "t", "dev", v, []byte{byte(v)}); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.PutEnvelope(ctx, "u", "dev", 9, []byte{9}); err != nil {
			t.Fatal(err)
		}
		e, err := s.Envelope(ctx, "t", "dev")
		if err != nil || e.Version != 7 || e.Raw[0] != 7 || e.Team != "t" || e.Env != "dev" {
			t.Errorf("latest = %+v, %v", e, err)
		}
	})
}

func TestDeleteEnvelopes_AllVersions_OthersKept(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		s, _ := openTest(t, b)
		ctx := context.Background()
		for _, v := range []uint64{1, 2} {
			_ = s.PutEnvelope(ctx, "t", "dev", v, []byte("x"))
		}
		_ = s.PutEnvelope(ctx, "t", "prod", 1, []byte("y"))
		n, err := s.DeleteEnvelopes(ctx, "t", "dev")
		if err != nil || n != 2 {
			t.Errorf("deleted %d, %v", n, err)
		}
		if _, err := s.Envelope(ctx, "t", "dev"); !errors.Is(err, ErrNotFound) {
			t.Errorf("dev after delete: %v", err)
		}
		if _, err := s.Envelope(ctx, "t", "prod"); err != nil {
			t.Errorf("prod after delete: %v", err)
		}
		if err := s.PutEnvelope(ctx, "t", "dev", 1, []byte("z")); err != nil {
			t.Errorf("recreate from version 1: %v", err)
		}
	})
}
