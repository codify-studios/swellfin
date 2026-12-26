package database

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
)

func TestWithSQLTx(t *testing.T) {
	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("transaction tests require swellfin_test database")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	store, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	t.Run("commits successful transaction", func(t *testing.T) {
		id := uuid.New()

		t.Cleanup(func() {
			cleanupCtx, cancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer cancel()

			err := store.Client.Workspace.
				DeleteOneID(id).
				Exec(cleanupCtx)

			if err != nil && !ent.IsNotFound(err) {
				t.Errorf("cleanup failed: %v", err)
			}
		})

		err := store.WithSQLTx(
			ctx,
			func(tx *sql.Tx) error {
				_, err := tx.ExecContext(
					ctx,
					`INSERT INTO workspaces (
						id,
						name,
						slug,
						created_at,
						updated_at
					) VALUES ($1, $2, $3, NOW(), NOW())`,
					id,
					"SQL Transaction Test",
					"sql-tx-"+id.String(),
				)

				return err
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		record, err := store.Client.Workspace.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}

		if record.ID != id {
			t.Fatalf(
				"expected workspace ID %s, got %s",
				id,
				record.ID,
			)
		}

		if record.Name != "SQL Transaction Test" {
			t.Fatalf("unexpected workspace name: %s", record.Name)
		}
	})

	t.Run("rolls back failed transaction", func(t *testing.T) {
		id := uuid.New()

		expectedErr := errors.New("transaction failure")

		t.Cleanup(func() {
			cleanupCtx, cancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer cancel()

			err := store.Client.Workspace.
				DeleteOneID(id).
				Exec(cleanupCtx)

			if err != nil && !ent.IsNotFound(err) {
				t.Errorf("cleanup failed: %v", err)
			}
		})

		err := store.WithSQLTx(
			ctx,
			func(tx *sql.Tx) error {
				_, err := tx.ExecContext(
					ctx,
					`INSERT INTO workspaces (
						id,
						name,
						slug,
						created_at,
						updated_at
					) VALUES ($1, $2, $3, NOW(), NOW())`,
					id,
					"Rollback Test",
					"sql-tx-"+id.String(),
				)
				if err != nil {
					return err
				}

				return expectedErr
			},
		)

		if !errors.Is(err, expectedErr) {
			t.Fatalf("expected transaction failure, got %v", err)
		}

		_, err = store.Client.Workspace.Get(ctx, id)
		if !ent.IsNotFound(err) {
			t.Fatalf("expected rolled back workspace, got %v", err)
		}
	})
}
