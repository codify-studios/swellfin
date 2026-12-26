package jobs

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/codify-studios/swellfin/internal/platform/database"
)

func TestRiverMigrations(t *testing.T) {
	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("migration tests require swellfin_test database")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		60*time.Second,
	)
	defer cancel()

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	db := store.SQLDB()

	schema := "river_test_" +
		strings.ReplaceAll(uuid.NewString(), "-", "")

	identifier := pgx.Identifier{schema}.Sanitize()

	_, err = db.ExecContext(
		ctx,
		"CREATE SCHEMA "+identifier,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		_, err := db.ExecContext(
			cleanupCtx,
			"DROP SCHEMA "+identifier+" CASCADE",
		)
		if err != nil {
			t.Errorf("cleanup migration schema: %v", err)
		}
	})

	t.Log("rejecting missing migrations")

	if err := checkMigrations(ctx, db, schema); err == nil {
		t.Fatal("expected missing migration error")
	}

	t.Log("applying River migrations to an empty schema")

	applied, err := migrateUp(ctx, db, schema)
	if err != nil {
		t.Fatal(err)
	}

	if applied == 0 {
		t.Fatal("expected pending migrations to be applied")
	}

	t.Log("validating applied migrations")

	if err := checkMigrations(ctx, db, schema); err != nil {
		t.Fatal(err)
	}

	t.Log("verifying required River tables")

	for _, table := range []string{
		"river_job",
		"river_migration",
	} {
		var exists bool

		err := db.QueryRowContext(
			ctx,
			`SELECT EXISTS (
				SELECT 1
				FROM information_schema.tables
				WHERE table_schema = $1
				AND table_name = $2
			)`,
			schema,
			table,
		).Scan(&exists)
		if err != nil {
			t.Fatal(err)
		}

		if !exists {
			t.Fatalf("missing River table: %s", table)
		}
	}

	t.Log("verifying migration idempotency")

	applied, err = migrateUp(ctx, db, schema)
	if err != nil {
		t.Fatal(err)
	}

	if applied != 0 {
		t.Fatalf(
			"expected zero pending migrations, got %d",
			applied,
		)
	}

	if err := checkMigrations(ctx, db, schema); err != nil {
		t.Fatal(err)
	}
}
