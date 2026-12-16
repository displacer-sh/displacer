package postgres

import (
	"context"
	"testing"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/datastoretest"
	"displacer.sh/displacer/internal/pgadmin"
)

func TestEngine_Conformance(t *testing.T) {
	t.Parallel()
	datastoretest.Run(t, datastoretest.Case{
		Engine: Engine{},
		Image:  "postgres:17-alpine",
		Env:    []string{"POSTGRES_USER=app", "POSTGRES_PASSWORD=pw", "POSTGRES_DB=app"},
		Port:   5432,
		Rewrites: []datastoretest.Rewrite{
			{In: "postgres://app:pw@db:5432/app", Want: "postgres://app:pw@db:5432/app__feat_x"},
			{In: "postgresql://app@db:5432/app?sslmode=disable", Want: "postgresql://app@db:5432/app__feat_x?sslmode=disable"},
		},
		Seed: func(ctx context.Context, s datastore.Server, ref string) error {
			_, err := pg(s).PsqlIn(ctx, ref, "CREATE TABLE marker (n int)", "INSERT INTO marker VALUES (1)")
			return err
		},
		Seen: func(ctx context.Context, s datastore.Server, ref string) (bool, error) {
			out, err := pg(s).PsqlIn(ctx, ref, "SELECT count(*) FROM pg_tables WHERE tablename = 'marker'")
			return out == "1", err
		},
	})
}

func pg(s datastore.Server) pgadmin.Server {
	return pgadmin.Server{User: s.User, Password: s.Password, Exec: pgadmin.Exec(s.Exec)}
}
