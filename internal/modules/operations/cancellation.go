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

type operationCanceler interface {
	CancelOperationTx(
		ctx context.Context,
		tx *sql.Tx,
		operationID uuid.UUID,
		jobID int64,
	) (rivertype.JobState, error)
}

func (s *Service) Cancel(
	ctx context.Context,
	actorID uuid.UUID,
	workspaceID uuid.UUID,
	operationID uuid.UUID,
) (CancellationResult, error) {
	if operationID == uuid.Nil {
		return CancellationResult{}, ErrInvalidInput
	}

	var result CancellationResult

	err := s.store.WithSharedTx(
		ctx,
		func(client *ent.Client, tx *sql.Tx) error {
			if err := requireOperator(
				ctx,
				client,
				actorID,
				workspaceID,
				true,
			); err != nil {
				return err
			}

			record, err := client.Operation.
				Query().
				Where(
					operation.IDEQ(operationID),
					operation.WorkspaceIDEQ(workspaceID),
				).
				ForUpdate().
				Only(ctx)
			if ent.IsNotFound(err) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}

			status := Status(record.Status)

			if status.IsTerminal() ||
				status == StatusCancelRequested {
				result = CancellationResult{
					Operation: toSummary(record),
					Changed:   false,
				}

				return nil
			}

			switch status {
			case StatusQueued, StatusRunning, StatusRetrying:
			default:
				return ErrConflict
			}

			canceler, ok := s.producer.(operationCanceler)
			if !ok {
				return ErrQueueUnavailable
			}

			jobState, err := canceler.CancelOperationTx(
				ctx,
				tx,
				record.ID,
				record.RiverJobID,
			)
			if err != nil {
				switch {
				case errors.Is(
					err,
					rivertype.ErrNotFound,
				):
					return ErrConflict

				case errors.Is(
					err,
					jobs.ErrOperationJobMismatch,
				):
					return ErrConflict

				case ctx.Err() != nil:
					return ctx.Err()

				default:
					return ErrQueueUnavailable
				}
			}

			now := time.Now().UTC()

			update := client.Operation.
				UpdateOne(record).
				SetCancelRequestedAt(now)

			switch jobState {
			case rivertype.JobStateCancelled:
				update.
					SetStatus(operation.StatusCanceled).
					SetFinishedAt(now).
					SetErrorCode("").
					ClearRunToken()

			case rivertype.JobStateRunning:
				update.SetStatus(
					operation.StatusCancelRequested,
				)

			default:
				return ErrConflict
			}

			updated, err := update.Save(ctx)
			if err != nil {
				return err
			}

			result = CancellationResult{
				Operation: toSummary(updated),
				Changed:   true,
			}

			return nil
		},
	)
	if err != nil {
		return CancellationResult{}, sanitizeOperationError(err)
	}

	if result.Changed {
		slog.InfoContext(
			ctx,
			"operation cancellation committed",
			"operation_id", operationID.String(),
			"workspace_id", workspaceID.String(),
			"actor_id", actorID.String(),
			"status", result.Operation.Status,
		)
	}

	return result, nil
}
