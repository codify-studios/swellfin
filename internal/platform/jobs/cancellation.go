package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/riverqueue/river/rivertype"
)

var ErrOperationJobMismatch = errors.New(
	"job does not belong to operation",
)

func (p *Producer) GetOperationJobTx(
	ctx context.Context,
	tx *sql.Tx,
	operationID uuid.UUID,
	jobID int64,
) (*rivertype.JobRow, error) {
	if p == nil || p.client == nil {
		return nil, errors.New("producer is required")
	}

	if tx == nil {
		return nil, errors.New("transaction is required")
	}

	if operationID == uuid.Nil {
		return nil, errors.New("operation ID is required")
	}

	if jobID <= 0 {
		return nil, errors.New("invalid job ID")
	}

	job, err := p.client.JobGetTx(
		ctx,
		tx,
		jobID,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"get operation job: %w",
			err,
		)
	}

	if job.Kind != (OperationArgs{}).Kind() {
		return nil, ErrOperationJobMismatch
	}

	var args OperationArgs

	if err := json.Unmarshal(
		job.EncodedArgs,
		&args,
	); err != nil {
		return nil, ErrOperationJobMismatch
	}

	if args.OperationID != operationID {
		return nil, ErrOperationJobMismatch
	}

	return job, nil
}

func (p *Producer) CancelOperationTx(
	ctx context.Context,
	tx *sql.Tx,
	operationID uuid.UUID,
	jobID int64,
) (rivertype.JobState, error) {
	if _, err := p.GetOperationJobTx(
		ctx,
		tx,
		operationID,
		jobID,
	); err != nil {
		return "", err
	}

	job, err := p.client.JobCancelTx(
		ctx,
		tx,
		jobID,
	)
	if err != nil {
		return "", fmt.Errorf(
			"cancel operation job: %w",
			err,
		)
	}

	return job.State, nil
}
