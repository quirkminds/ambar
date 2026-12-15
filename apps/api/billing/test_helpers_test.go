package billing

import (
	"context"
	"testing"

	"ambar/api/vaults"
	"github.com/jackc/pgx/v5/pgxpool"
)

func insertBillingTestUser(ctx context.Context, t *testing.T, db *pgxpool.Pool) string {
	t.Helper()

	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	var user string
	if err := tx.QueryRow(ctx, "INSERT INTO users(email) VALUES(gen_random_uuid()::text || '@example.com') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := vaults.CreatePersonal(ctx, tx, user); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return user
}
