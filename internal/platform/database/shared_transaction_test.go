package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
)

func TestWithSharedTx(t *testing.T) {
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

	expectedErr := errors.New("shared transaction failure")

	tests := []struct {
		name      string
		resultErr error
	}{
		{
			name: "commits Ent and SQL changes together",
		},
		{
			name:      "rolls back Ent and SQL changes together",
			resultErr: expectedErr,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			entID := uuid.New()
			sqlID := uuid.New()

			t.Cleanup(func() {
				cleanupCtx, cancel := context.WithTimeout(
					context.Background(),
					5*time.Second,
				)
				defer cancel()

				for _, id := range []uuid.UUID{entID, sqlID} {
					err := store.Client.Workspace.
						DeleteOneID(id).
						Exec(cleanupCtx)

					if err != nil && !ent.IsNotFound(err) {
						t.Errorf("cleanup failed: %v", err)
					}
				}
			})

			err := store.WithSharedTx(
				ctx,
				func(client *ent.Client, tx *sql.Tx) error {
					_, err := client.Workspace.Create().
						SetID(entID).
						SetName("Ent Transaction Test").
						SetSlug("shared-ent-" + entID.String()).
						Save(ctx)
					if err != nil {
						return err
					}

					var name string

					err = tx.QueryRowContext(
						ctx,
						`SELECT name FROM workspaces WHERE id = $1`,
						entID,
					).Scan(&name)
					if err != nil {
						return err
					}

					if name != "Ent Transaction Test" {
						return fmt.Errorf(
							"unexpected Ent workspace name: %s",
							name,
						)
					}

					_, err = tx.ExecContext(
						ctx,
						`INSERT INTO workspaces (
							id,
							name,
							slug,
							created_at,
							updated_at
						) VALUES ($1, $2, $3, NOW(), NOW())`,
						sqlID,
						"SQL Transaction Test",
						"shared-sql-"+sqlID.String(),
					)
					if err != nil {
						return err
					}

					record, err := client.Workspace.Get(
						ctx,
						sqlID,
					)
					if err != nil {
						return err
					}

					if record.Name != "SQL Transaction Test" {
						return fmt.Errorf(
							"unexpected SQL workspace name: %s",
							record.Name,
						)
					}

					for _, id := range []uuid.UUID{entID, sqlID} {
						_, err := store.Client.Workspace.Get(
							ctx,
							id,
						)
						if !ent.IsNotFound(err) {
							return fmt.Errorf(
								"uncommitted workspace visible or query failed: %v",
								err,
							)
						}
					}

					return test.resultErr
				},
			)

			if !errors.Is(err, test.resultErr) {
				t.Fatalf(
					"expected error %v, got %v",
					test.resultErr,
					err,
				)
			}

			for _, id := range []uuid.UUID{entID, sqlID} {
				record, err := store.Client.Workspace.Get(
					ctx,
					id,
				)

				if test.resultErr != nil {
					if !ent.IsNotFound(err) {
						t.Fatalf(
							"expected rolled back workspace, got %v",
							err,
						)
					}

					continue
				}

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
			}
		})
	}
}
