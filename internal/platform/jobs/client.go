package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
)

const (
	OperationQueue       = "operations"
	OperationMaxAttempts = 3
)

type OperationArgs struct {
	OperationID uuid.UUID `json:"operationId"`
}

func (OperationArgs) Kind() string {
	return "swellfin_operation"
}

type Producer struct {
	client *river.Client[*sql.Tx]
}

func NewProducer(
	ctx context.Context,
	db *sql.DB,
) (*Producer, error) {
	if db == nil {
		return nil, errors.New("database is required")
	}

	if err := CheckMigrations(ctx, db); err != nil {
		return nil, err
	}

	client, err := river.NewClient(
		riverdatabasesql.New(db),
		&river.Config{
			Schema:   schemaName,
			Logger:   slog.Default(),
			PollOnly: true,
		},
	)
	if err != nil {
		return nil, fmt.Errorf(
			"initialize river producer: %w",
			err,
		)
	}

	return &Producer{
		client: client,
	}, nil
}

// EnqueueOperationTx inserts an operation job within an
// existing database transaction.
func (p *Producer) EnqueueOperationTx(
	ctx context.Context,
	tx *sql.Tx,
	operationID uuid.UUID,
) (int64, error) {
	if tx == nil {
		return 0, errors.New("transaction is required")
	}

	if operationID == uuid.Nil {
		return 0, errors.New("operation ID is required")
	}

	result, err := p.client.InsertTx(
		ctx,
		tx,
		OperationArgs{
			OperationID: operationID,
		},
		&river.InsertOpts{
			Queue:       OperationQueue,
			MaxAttempts: OperationMaxAttempts,
			UniqueOpts: river.UniqueOpts{
				ByArgs: true,
			},
		},
	)
	if err != nil {
		return 0, fmt.Errorf(
			"enqueue operation: %w",
			err,
		)
	}

	return result.Job.ID, nil
}
