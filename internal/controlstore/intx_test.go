package controlstore

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"displacer.sh/displacer/internal/controlstore/storetest"
)

func TestInTx_FnResult_CommitsOrRollsBack(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		errFn := errors.New("fn failed")
		cases := []struct {
			name    string
			fnErr   error
			wantErr error
			want    int
		}{
			{"fn succeeds", nil, nil, 1},
			{"fn fails", errFn, errFn, 0},
		}
		for _, tt := range cases {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				s, _ := openTest(t, b)
				ctx := context.Background()
				err := s.InTx(ctx, func(tx *sql.Tx) error {
					if _, err := tx.ExecContext(ctx, `INSERT INTO invites (code_hash, team, person_id, identity, created, expires)
						VALUES ('h', 't', '', '', 0, 0)`); err != nil {
						return err
					}
					return tt.fnErr
				})
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("InTx = %v, want %v", err, tt.wantErr)
				}
				var n int
				if err := s.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM invites`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if n != tt.want {
					t.Errorf("%d invites after InTx, want %d", n, tt.want)
				}
			})
		}
	})
}
