package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
)

func TestRiverProducer(t *testing.T) {
	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("producer tests require swellfin_test database")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	producer, err := NewProducer(ctx, store.SQLDB())
	if err != nil {
		t.Fatal(err)
	}

	t.Run("rejects invalid input", func(t *testing.T) {
		_, err := producer.EnqueueOperationTx(
			ctx,
			nil,
			uuid.New(),
		)
		if err == nil {
			t.Fatal("expected missing transaction error")
		}

		err = store.WithSQLTx(
			ctx,
			func(tx *sql.Tx) error {
				_, err := producer.EnqueueOperationTx(
					ctx,
					tx,
					uuid.Nil,
				)
				if err == nil {
					return errors.New(
						"expected missing operation ID error",
					)
				}

				return nil
			},
		)
		if err != nil {
			t.Fatal(err)
		}
	})

	expectedErr := errors.New("operation transaction failure")

	tests := []struct {
		name      string
		resultErr error
	}{
		{
			name: "commits application state and job together",
		},
		{
			name:      "rolls back application state and job together",
			resultErr: expectedErr,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			workspaceID := uuid.New()
			operationID := uuid.New()

			var jobID int64

			t.Cleanup(func() {
				cleanupCtx, cancel := context.WithTimeout(
					context.Background(),
					5*time.Second,
				)
				defer cancel()

				_, err := store.SQLDB().ExecContext(
					cleanupCtx,
					`DELETE FROM public.river_job
					WHERE kind = $1
					AND args->>'operationId' = $2`,
					OperationArgs{}.Kind(),
					operationID.String(),
				)
				if err != nil {
					t.Errorf("cleanup jobs: %v", err)
				}

				err = store.Client.Workspace.
					DeleteOneID(workspaceID).
					Exec(cleanupCtx)

				if err != nil && !ent.IsNotFound(err) {
					t.Errorf("cleanup workspace: %v", err)
				}
			})

			err := store.WithSharedTx(
				ctx,
				func(client *ent.Client, tx *sql.Tx) error {
					_, err := client.Workspace.Create().
						SetID(workspaceID).
						SetName("River Transaction Test").
						SetSlug("river-test-" + workspaceID.String()).
						Save(ctx)
					if err != nil {
						return err
					}

					jobID, err = producer.EnqueueOperationTx(
						ctx,
						tx,
						operationID,
					)
					if err != nil {
						return err
					}

					if jobID <= 0 {
						return errors.New("invalid River job ID")
					}

					job, err := producer.client.JobGetTx(
						ctx,
						tx,
						jobID,
					)
					if err != nil {
						return err
					}

					if job.Kind != (OperationArgs{}).Kind() {
						return fmt.Errorf(
							"unexpected job kind: %s",
							job.Kind,
						)
					}

					if job.Queue != OperationQueue {
						return fmt.Errorf(
							"unexpected queue: %s",
							job.Queue,
						)
					}

					if job.MaxAttempts != OperationMaxAttempts {
						return fmt.Errorf(
							"unexpected maximum attempts: %d",
							job.MaxAttempts,
						)
					}

					var args map[string]string

					if err := json.Unmarshal(
						job.EncodedArgs,
						&args,
					); err != nil {
						return err
					}

					if len(args) != 1 ||
						args["operationId"] != operationID.String() {
						return errors.New("unexpected job arguments")
					}

					duplicateID, err := producer.EnqueueOperationTx(
						ctx,
						tx,
						operationID,
					)
					if err != nil {
						return err
					}

					if duplicateID != jobID {
						return errors.New("duplicate job created")
					}

					_, err = producer.client.JobGet(
						ctx,
						jobID,
					)
					if !errors.Is(err, river.ErrNotFound) {
						return fmt.Errorf(
							"unexpected uncommitted job visibility: %v",
							err,
						)
					}

					_, err = store.Client.Workspace.Get(
						ctx,
						workspaceID,
					)
					if !ent.IsNotFound(err) {
						return fmt.Errorf(
							"unexpected uncommitted workspace visibility: %v",
							err,
						)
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

			_, workspaceErr := store.Client.Workspace.Get(
				ctx,
				workspaceID,
			)

			_, jobErr := producer.client.JobGet(
				ctx,
				jobID,
			)

			if test.resultErr != nil {
				if !ent.IsNotFound(workspaceErr) {
					t.Fatalf(
						"expected rolled back workspace, got %v",
						workspaceErr,
					)
				}

				if !errors.Is(jobErr, river.ErrNotFound) {
					t.Fatalf(
						"expected rolled back job, got %v",
						jobErr,
					)
				}

				return
			}

			if workspaceErr != nil {
				t.Fatal(workspaceErr)
			}

			if jobErr != nil {
				t.Fatal(jobErr)
			}
		})
	}
}
