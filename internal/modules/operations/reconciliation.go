package operations

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river/rivertype"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/operation"
	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

const (
	DefaultReconciliationInterval = 30 * time.Second
	DefaultReconciliationGrace    = 30 * time.Second
	DefaultReconciliationBatch    = 50
	MaxReconciliationBatch        = 100

	ErrorCodeJobMismatch      = "job_mismatch"
	ErrorCodeJobStateMismatch = "job_state_mismatch"
)

type operationReconcileQueue interface {
	operationCanceler

	GetOperationJobTx(
		ctx context.Context,
		tx *sql.Tx,
		operationID uuid.UUID,
		jobID int64,
	) (*rivertype.JobRow, error)
}

type ReconciliationResult struct {
	Scanned    int
	Changed    int
	NextCursor uuid.UUID
	HasMore    bool
}

func (s *Service) ReconcileBatch(
	ctx context.Context,
	afterID uuid.UUID,
	olderThan time.Time,
	limit int,
) (ReconciliationResult, error) {
	if olderThan.IsZero() ||
		limit < 1 ||
		limit > MaxReconciliationBatch {
		return ReconciliationResult{}, ErrInvalidInput
	}

	queue, ok := s.producer.(operationReconcileQueue)
	if !ok {
		return ReconciliationResult{}, ErrQueueUnavailable
	}

	ids, err := s.reconciliationCandidates(
		ctx,
		afterID,
		olderThan,
		limit,
	)
	if err != nil {
		return ReconciliationResult{}, sanitizeOperationError(err)
	}

	result := ReconciliationResult{
		NextCursor: afterID,
		HasMore:    len(ids) == limit,
	}

	for _, id := range ids {
		changed, err := s.reconcileOperation(
			ctx,
			queue,
			id,
			olderThan,
		)
		if err != nil {
			return result, sanitizeOperationError(err)
		}

		result.Scanned++
		result.NextCursor = id

		if changed {
			result.Changed++
		}
	}

	return result, nil
}

func (s *Service) reconciliationCandidates(
	ctx context.Context,
	afterID uuid.UUID,
	olderThan time.Time,
	limit int,
) ([]uuid.UUID, error) {
	rows, err := s.store.SQLDB().QueryContext(
		ctx,
		`SELECT id
		 FROM public.operations
		 WHERE id > $1
		   AND updated_at <= $2
		   AND status IN (
		       'queued',
		       'running',
		       'retrying',
		       'cancel_requested'
		   )
		 ORDER BY id
		 LIMIT $3`,
		afterID,
		olderThan,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := make([]uuid.UUID, 0, limit)

	for rows.Next() {
		var id uuid.UUID

		if err := rows.Scan(&id); err != nil {
			return nil, err
		}

		ids = append(ids, id)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return ids, nil
}

func (s *Service) reconcileOperation(
	ctx context.Context,
	queue operationReconcileQueue,
	operationID uuid.UUID,
	olderThan time.Time,
) (bool, error) {
	var changed bool
	var reconciledStatus Status

	err := s.store.WithSharedTx(
		ctx,
		func(client *ent.Client, tx *sql.Tx) error {
			record, err := client.Operation.
				Query().
				Where(operation.IDEQ(operationID)).
				ForUpdate().
				Only(ctx)
			if ent.IsNotFound(err) {
				return nil
			}
			if err != nil {
				return err
			}

			status := Status(record.Status)

			if status.IsTerminal() ||
				record.UpdatedAt.After(olderThan) {
				return nil
			}

			nextStatus := status
			errorCode := ""

			job, err := queue.GetOperationJobTx(
				ctx,
				tx,
				record.ID,
				record.RiverJobID,
			)

			switch {
			case errors.Is(err, rivertype.ErrNotFound):
				nextStatus = StatusFailed
				errorCode = ErrorCodeJobMissing

			case errors.Is(err, jobs.ErrOperationJobMismatch):
				nextStatus = StatusFailed
				errorCode = ErrorCodeJobMismatch

			case err != nil:
				if ctx.Err() != nil {
					return ctx.Err()
				}

				return ErrQueueUnavailable

			default:
				jobState := job.State

				if status == StatusCancelRequested {
					switch jobState {
					case rivertype.JobStateAvailable,
						rivertype.JobStatePending,
						rivertype.JobStateScheduled,
						rivertype.JobStateRetryable:

						jobState, err = queue.CancelOperationTx(
							ctx,
							tx,
							record.ID,
							record.RiverJobID,
						)
						if err != nil {
							if ctx.Err() != nil {
								return ctx.Err()
							}

							return ErrQueueUnavailable
						}
					}
				}

				switch jobState {
				case rivertype.JobStateRunning:
					// River owns recovery of running jobs.
					return nil

				case rivertype.JobStateCancelled:
					nextStatus = StatusCanceled

				case rivertype.JobStateCompleted:
					// A completed queue job alone is not proof
					// of successful application execution.
					nextStatus = StatusFailed
					errorCode = ErrorCodeJobStateMismatch

				case rivertype.JobStateDiscarded:
					nextStatus = StatusFailed
					errorCode = ErrorCodeExecutionFailed

					if job.Attempt >= record.MaxAttempts {
						errorCode = ErrorCodeAttemptsExhausted
					}

				case rivertype.JobStateAvailable,
					rivertype.JobStatePending,
					rivertype.JobStateScheduled,
					rivertype.JobStateRetryable:

					if job.Attempt >= record.MaxAttempts {
						nextStatus = StatusFailed
						errorCode = ErrorCodeAttemptsExhausted
					} else if status == StatusRunning {
						nextStatus = StatusRetrying
						errorCode = ErrorCodeWorkerInterrupted
					}

				default:
					return ErrOperationFailed
				}
			}

			if nextStatus == status {
				return nil
			}

			now := time.Now().UTC()

			update := client.Operation.
				UpdateOne(record).
				SetStatus(operation.Status(nextStatus)).
				SetErrorCode(errorCode).
				ClearRunToken()

			if nextStatus.IsTerminal() {
				update.SetFinishedAt(now)
			}

			if nextStatus == StatusCanceled &&
				record.CancelRequestedAt == nil {
				update.SetCancelRequestedAt(now)
			}

			if _, err := update.Save(ctx); err != nil {
				return err
			}

			changed = true
			reconciledStatus = nextStatus

			return nil
		},
	)
	if err != nil {
		return false, sanitizeOperationError(err)
	}

	if changed {
		slog.InfoContext(
			ctx,
			"operation reconciled",
			"operation_id", operationID.String(),
			"status", reconciledStatus,
		)
	}

	return changed, nil
}
