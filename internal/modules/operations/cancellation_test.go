package operations

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river/rivertype"

	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

type cancellationTestProducer struct {
	operationEnqueuer
	operationCanceler
}

type operationCancelFunc func(
	context.Context,
	*sql.Tx,
	uuid.UUID,
	int64,
) (rivertype.JobState, error)

func (fn operationCancelFunc) CancelOperationTx(
	ctx context.Context,
	tx *sql.Tx,
	operationID uuid.UUID,
	jobID int64,
) (rivertype.JobState, error) {
	return fn(ctx, tx, operationID, jobID)
}

func configureCancellationTestProducer(
	t *testing.T,
	f operationFixture,
) *jobs.Producer {
	t.Helper()

	producer, err := jobs.NewProducer(
		f.ctx,
		f.store.SQLDB(),
	)
	if err != nil {
		t.Fatal(err)
	}

	f.service.producer = cancellationTestProducer{
		operationEnqueuer: f.service.producer,
		operationCanceler: producer,
	}

	return producer
}

func readCancellationTestJob(
	t *testing.T,
	f operationFixture,
	producer *jobs.Producer,
	operationID uuid.UUID,
	jobID int64,
) *rivertype.JobRow {
	t.Helper()

	var job *rivertype.JobRow

	err := f.store.WithSQLTx(
		f.ctx,
		func(tx *sql.Tx) error {
			var err error

			job, err = producer.GetOperationJobTx(
				f.ctx,
				tx,
				operationID,
				jobID,
			)

			return err
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return job
}

func TestOperationCancellationIntegration(t *testing.T) {
	f := newOperationFixture(t)

	producer := configureCancellationTestProducer(t, f)

	record := createExecutionTestOperation(t, f)

	t.Log("rejecting unauthorized cancellation")

	for _, actorID := range []uuid.UUID{
		f.memberID,
		f.viewerID,
		f.outsiderID,
	} {
		_, err := f.service.Cancel(
			f.ctx,
			actorID,
			f.workspaceID,
			record.ID,
		)
		if !errors.Is(err, workspaces.ErrAccessDenied) {
			t.Fatalf("expected access denied, got %v", err)
		}
	}

	t.Log("rejecting cancellation through a foreign workspace")

	_, err := f.service.Cancel(
		f.ctx,
		f.ownerID,
		f.foreignWorkspaceID,
		record.ID,
	)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected operation not found, got %v", err)
	}

	t.Log("rejecting mismatched operation and job identifiers")

	err = f.store.WithSQLTx(
		f.ctx,
		func(tx *sql.Tx) error {
			_, err := producer.CancelOperationTx(
				f.ctx,
				tx,
				uuid.New(),
				record.RiverJobID,
			)

			return err
		},
	)
	if !errors.Is(err, jobs.ErrOperationJobMismatch) {
		t.Fatalf("expected job mismatch, got %v", err)
	}

	job := readCancellationTestJob(
		t,
		f,
		producer,
		record.ID,
		record.RiverJobID,
	)

	if job.State != rivertype.JobStateAvailable {
		t.Fatalf("unexpected job state: %s", job.State)
	}

	t.Log("canceling a queued operation")

	result, err := f.service.Cancel(
		f.ctx,
		f.adminID,
		f.workspaceID,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !result.Changed {
		t.Fatal("expected cancellation state change")
	}

	if result.Operation.Status != StatusCanceled {
		t.Fatalf(
			"unexpected operation status: %s",
			result.Operation.Status,
		)
	}

	if result.Operation.FinishedAt == nil {
		t.Fatal("expected completion timestamp")
	}

	if result.Operation.CancelRequestedAt == nil {
		t.Fatal("expected cancellation timestamp")
	}

	if result.Operation.AttemptCount != 0 {
		t.Fatal("queued operation must not have execution attempts")
	}

	job = readCancellationTestJob(
		t,
		f,
		producer,
		record.ID,
		record.RiverJobID,
	)

	if job.State != rivertype.JobStateCancelled {
		t.Fatalf("unexpected job state: %s", job.State)
	}

	t.Log("verifying cancellation idempotency")

	repeated, err := f.service.Cancel(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if repeated.Changed {
		t.Fatal("repeated cancellation changed operation")
	}

	if repeated.Operation.Status != StatusCanceled {
		t.Fatal("unexpected repeated cancellation status")
	}
}

func TestOperationCancellationRollback(t *testing.T) {
	f := newOperationFixture(t)

	producer := configureCancellationTestProducer(t, f)

	record := createExecutionTestOperation(t, f)

	originalProducer := f.service.producer

	f.service.producer = cancellationTestProducer{
		operationEnqueuer: originalProducer,

		operationCanceler: operationCancelFunc(
			func(
				ctx context.Context,
				tx *sql.Tx,
				operationID uuid.UUID,
				jobID int64,
			) (rivertype.JobState, error) {
				if _, err := producer.CancelOperationTx(
					ctx,
					tx,
					operationID,
					jobID,
				); err != nil {
					return "", err
				}

				return "", errors.New(
					"simulated failure after queue cancellation",
				)
			},
		),
	}

	t.Log("rolling back queue cancellation")

	_, err := f.service.Cancel(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		record.ID,
	)
	if !errors.Is(err, ErrQueueUnavailable) {
		t.Fatalf("expected queue unavailable, got %v", err)
	}

	current, err := f.store.Client.Operation.Get(
		f.ctx,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if Status(current.Status) != StatusQueued {
		t.Fatal("operation state changed despite rollback")
	}

	if current.CancelRequestedAt != nil {
		t.Fatal("cancellation timestamp persisted after rollback")
	}

	job := readCancellationTestJob(
		t,
		f,
		producer,
		record.ID,
		record.RiverJobID,
	)

	if job.State != rivertype.JobStateAvailable {
		t.Fatal("queue cancellation was not rolled back")
	}

	t.Log("retrying cancellation after rollback")

	f.service.producer = originalProducer

	result, err := f.service.Cancel(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !result.Changed ||
		result.Operation.Status != StatusCanceled {
		t.Fatal("expected successful cancellation")
	}
}

func TestOperationRunningCancellation(t *testing.T) {
	f := newOperationFixture(t)

	worker, err := NewWorker(f.service)
	if err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{}, 1)

	worker.execute = func(
		ctx context.Context,
		_ Execution,
	) error {
		started <- struct{}{}

		<-ctx.Done()

		return ctx.Err()
	}

	client := newTestWorkerClient(t, f, worker)

	configureCancellationTestProducer(t, f)

	record := createExecutionTestOperation(t, f)

	t.Log("waiting for worker execution")

	select {
	case <-started:
	case <-time.After(15 * time.Second):
		t.Fatal("worker did not start")
	case <-f.ctx.Done():
		t.Fatal(f.ctx.Err())
	}

	t.Log("requesting cancellation of a running operation")

	result, err := f.service.Cancel(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !result.Changed {
		t.Fatal("expected cancellation state change")
	}

	if result.Operation.Status != StatusCancelRequested {
		t.Fatalf(
			"unexpected operation status: %s",
			result.Operation.Status,
		)
	}

	t.Log("waiting for worker cancellation acknowledgment")

	waitForWorkerResult(
		t,
		f,
		client,
		record.ID,
		record.RiverJobID,
		StatusCanceled,
		rivertype.JobStateCancelled,
		1,
	)

	current, err := f.store.Client.Operation.Get(
		f.ctx,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if current.RunToken != nil {
		t.Fatal("execution token was not cleared")
	}

	if current.FinishedAt == nil {
		t.Fatal("expected cancellation completion timestamp")
	}

	if current.CancelRequestedAt == nil {
		t.Fatal("expected cancellation request timestamp")
	}
}
