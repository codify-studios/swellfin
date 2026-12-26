package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
)

const (
	DefaultWorkerConcurrency = 4
	MaxWorkerConcurrency     = 16
)

func NewWorkerClient(
	ctx context.Context,
	db *sql.DB,
	worker river.Worker[OperationArgs],
	maxWorkers int,
) (*river.Client[*sql.Tx], error) {
	if db == nil {
		return nil, errors.New("database is required")
	}

	if worker == nil {
		return nil, errors.New("operation worker is required")
	}

	if maxWorkers < 1 || maxWorkers > MaxWorkerConcurrency {
		return nil, fmt.Errorf(
			"worker concurrency must be between 1 and %d",
			MaxWorkerConcurrency,
		)
	}

	if err := CheckMigrations(ctx, db); err != nil {
		return nil, err
	}

	workers := river.NewWorkers()

	if err := river.AddWorkerSafely[OperationArgs](
		workers,
		worker,
	); err != nil {
		return nil, fmt.Errorf(
			"register operation worker: %w",
			err,
		)
	}

	client, err := river.NewClient(
		riverdatabasesql.New(db),
		&river.Config{
			Schema:               schemaName,
			Logger:               slog.Default(),
			PollOnly:             true,
			FetchOnlyKnownKinds:  true,
			FetchPollInterval:    time.Second,
			JobTimeout:           time.Minute,
			RescueStuckJobsAfter: 2 * time.Minute,

			Queues: map[string]river.QueueConfig{
				OperationQueue: {
					MaxWorkers: maxWorkers,
				},
			},

			Workers: workers,
		},
	)
	if err != nil {
		return nil, fmt.Errorf(
			"initialize river worker client: %w",
			err,
		)
	}

	return client, nil
}
