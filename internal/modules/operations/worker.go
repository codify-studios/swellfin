package operations

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

var (
	errOperationCanceled = errors.New("operation canceled")
	errUnsupportedKind   = errors.New("unsupported operation kind")
)

type Worker struct {
	river.WorkerDefaults[jobs.OperationArgs]

	service *Service
	execute func(context.Context, Execution) error
}

func NewWorker(service *Service) (*Worker, error) {
	if service == nil {
		return nil, ErrOperationFailed
	}

	return &Worker{
		service: service,
		execute: executeOperation,
	}, nil
}

func (w *Worker) Timeout(
	_ *river.Job[jobs.OperationArgs],
) time.Duration {
	return time.Minute
}

func (w *Worker) Work(
	ctx context.Context,
	job *river.Job[jobs.OperationArgs],
) error {
	if job == nil || job.JobRow == nil {
		return river.JobCancel(ErrInvalidInput)
	}

	execution, err := w.service.BeginExecution(
		ctx,
		job.Args.OperationID,
		job.ID,
		job.Attempt,
	)
	if err != nil {
		if errors.Is(err, ErrNotFound) ||
			errors.Is(err, ErrInvalidInput) {
			return river.JobCancel(err)
		}

		return err
	}

	if !execution.ShouldRun() {
		switch execution.Status {
		case StatusSucceeded:
			return nil

		case StatusCanceled:
			return river.JobCancel(errOperationCanceled)

		case StatusFailed:
			return river.JobCancel(ErrOperationFailed)

		default:
			return ErrOperationFailed
		}
	}

	outcome := w.runAttempt(ctx, execution)

	finishCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		5*time.Second,
	)
	defer cancel()

	status, err := w.service.FinishExecution(
		finishCtx,
		execution,
		outcome,
	)
	if err != nil {
		return err
	}

	slog.InfoContext(
		finishCtx,
		"operation execution finished",
		"operation_id", execution.OperationID.String(),
		"job_id", execution.JobID,
		"attempt", execution.Attempt,
		"status", status,
	)

	switch status {
	case StatusSucceeded:
		return nil

	case StatusCanceled:
		return river.JobCancel(errOperationCanceled)

	case StatusRetrying, StatusFailed:
		switch outcome {
		case OutcomeInterrupted:
			return river.JobSnooze(0)

		case OutcomeTimeout:
			return context.DeadlineExceeded

		case OutcomeUnsupportedKind:
			return river.JobCancel(errUnsupportedKind)

		default:
			return ErrOperationFailed
		}

	default:
		return ErrOperationFailed
	}
}

func (w *Worker) runAttempt(
	ctx context.Context,
	execution Execution,
) (outcome ExecutionOutcome) {
	workCtx, cancel := context.WithTimeout(
		ctx,
		execution.Timeout,
	)
	defer cancel()

	defer func() {
		if recover() != nil {
			outcome = OutcomeFailed
		}
	}()

	err := w.execute(workCtx, execution)

	switch {
	case errors.Is(
		workCtx.Err(),
		context.DeadlineExceeded,
	):
		return OutcomeTimeout

	case errors.Is(ctx.Err(), context.Canceled):
		return OutcomeInterrupted

	case errors.Is(err, errUnsupportedKind):
		return OutcomeUnsupportedKind

	case err != nil:
		return OutcomeFailed

	default:
		return OutcomeSucceeded
	}
}

func executeOperation(
	ctx context.Context,
	execution Execution,
) error {
	switch execution.Kind {
	case KindNoop:
		return ctx.Err()

	default:
		return errUnsupportedKind
	}
}
