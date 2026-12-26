package operations

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/operation"
)

type Execution struct {
	OperationID uuid.UUID
	JobID       int64
	Attempt     int
	RunToken    uuid.UUID `json:"-"`
	Kind        Kind
	Timeout     time.Duration
	Status      Status
}

func (e Execution) ShouldRun() bool {
	return e.Status == StatusRunning &&
		e.RunToken != uuid.Nil
}

type ExecutionOutcome string

const (
	OutcomeSucceeded       ExecutionOutcome = "succeeded"
	OutcomeFailed          ExecutionOutcome = "failed"
	OutcomeTimeout         ExecutionOutcome = "timeout"
	OutcomeInterrupted     ExecutionOutcome = "interrupted"
	OutcomeUnsupportedKind ExecutionOutcome = "unsupported_kind"
)

// BeginExecution reserves an execution attempt for an
// internal worker.
func (s *Service) BeginExecution(
	ctx context.Context,
	operationID uuid.UUID,
	jobID int64,
	attempt int,
) (Execution, error) {
	if operationID == uuid.Nil ||
		jobID <= 0 ||
		attempt <= 0 {
		return Execution{}, ErrInvalidInput
	}

	var execution Execution

	err := database.WithTx(
		ctx,
		s.store.Client,
		func(client *ent.Client) error {
			record, err := client.Operation.
				Query().
				Where(operation.IDEQ(operationID)).
				ForUpdate().
				Only(ctx)
			if ent.IsNotFound(err) {
				return ErrNotFound
			}

			if err != nil {
				return err
			}

			if record.RiverJobID != jobID {
				return ErrStaleExecution
			}

			status := Status(record.Status)

			execution = Execution{
				OperationID: record.ID,
				JobID:       jobID,
				Attempt:     attempt,
				Kind:        Kind(record.Kind),
				Timeout: time.Duration(record.TimeoutSeconds) *
					time.Second,
				Status: status,
			}

			if status.IsTerminal() {
				return nil
			}

			if attempt < record.AttemptCount {
				return ErrStaleExecution
			}

			if attempt > record.MaxAttempts {
				return ErrConflict
			}

			if status == StatusCancelRequested {
				if record.RunToken != nil &&
					attempt <= record.AttemptCount {
					return ErrStaleExecution
				}

				_, err := client.Operation.
					UpdateOneID(record.ID).
					SetStatus(operation.StatusCanceled).
					SetFinishedAt(time.Now().UTC()).
					ClearRunToken().
					SetErrorCode("").
					Save(ctx)
				if err != nil {
					return err
				}

				execution.Status = StatusCanceled

				return nil
			}

			switch status {
			case StatusQueued,
				StatusRunning,
				StatusRetrying:

			default:
				return ErrConflict
			}

			if attempt == record.AttemptCount {
				if status != StatusRetrying ||
					record.ErrorCode != ErrorCodeWorkerInterrupted {
					return ErrStaleExecution
				}
			}

			runToken := uuid.New()

			builder := client.Operation.
				UpdateOneID(record.ID).
				SetStatus(operation.StatusRunning).
				SetAttemptCount(attempt).
				SetRunToken(runToken).
				SetErrorCode("")

			if record.StartedAt == nil {
				builder.SetStartedAt(time.Now().UTC())
			}

			if _, err := builder.Save(ctx); err != nil {
				return err
			}

			execution.RunToken = runToken
			execution.Status = StatusRunning

			return nil
		},
	)
	if err != nil {
		return Execution{}, sanitizeOperationError(err)
	}

	return execution, nil
}

// FinishExecution persists the result of an execution attempt.
// Only the currently assigned run token may finish an operation.
func (s *Service) FinishExecution(
	ctx context.Context,
	execution Execution,
	outcome ExecutionOutcome,
) (Status, error) {
	if execution.OperationID == uuid.Nil ||
		execution.JobID <= 0 ||
		execution.Attempt <= 0 ||
		execution.RunToken == uuid.Nil {
		return "", ErrInvalidInput
	}

	switch outcome {
	case OutcomeSucceeded,
		OutcomeFailed,
		OutcomeTimeout,
		OutcomeInterrupted,
		OutcomeUnsupportedKind:

	default:
		return "", ErrInvalidInput
	}

	var result Status

	err := database.WithTx(
		ctx,
		s.store.Client,
		func(client *ent.Client) error {
			record, err := client.Operation.
				Query().
				Where(operation.IDEQ(execution.OperationID)).
				ForUpdate().
				Only(ctx)
			if ent.IsNotFound(err) {
				return ErrNotFound
			}

			if err != nil {
				return err
			}

			if record.RiverJobID != execution.JobID ||
				record.AttemptCount != execution.Attempt ||
				record.RunToken == nil ||
				*record.RunToken != execution.RunToken {
				return ErrStaleExecution
			}

			status := Status(record.Status)

			if status != StatusRunning &&
				status != StatusCancelRequested {
				return ErrStaleExecution
			}

			var nextStatus Status
			var errorCode string

			if status == StatusCancelRequested {
				nextStatus = StatusCanceled
			} else {
				switch outcome {
				case OutcomeSucceeded:
					nextStatus = StatusSucceeded

				case OutcomeInterrupted:
					nextStatus = StatusRetrying
					errorCode = ErrorCodeWorkerInterrupted

				case OutcomeUnsupportedKind:
					nextStatus = StatusFailed
					errorCode = ErrorCodeUnsupportedKind

				case OutcomeFailed, OutcomeTimeout:
					if outcome == OutcomeTimeout {
						errorCode = ErrorCodeTimeout
					} else {
						errorCode = ErrorCodeExecutionFailed
					}

					if record.AttemptCount >= record.MaxAttempts {
						nextStatus = StatusFailed
					} else {
						nextStatus = StatusRetrying
					}
				}
			}

			builder := client.Operation.
				UpdateOneID(record.ID).
				SetStatus(operation.Status(nextStatus)).
				SetErrorCode(errorCode).
				ClearRunToken()

			if nextStatus.IsTerminal() {
				builder.SetFinishedAt(time.Now().UTC())
			}

			if _, err := builder.Save(ctx); err != nil {
				return err
			}

			result = nextStatus

			return nil
		},
	)
	if err != nil {
		return "", sanitizeOperationError(err)
	}

	return result, nil
}
