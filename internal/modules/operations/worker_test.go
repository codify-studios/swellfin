package operations

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivertype"

	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

type workerTestRetryPolicy struct{}

func (workerTestRetryPolicy) NextRetry(
	_ *rivertype.JobRow,
) time.Time {
	return time.Now().Add(time.Hour)
}

func newTestWorkerClient(
	t *testing.T,
	f operationFixture,
	worker *Worker,
) *river.Client[*sql.Tx] {
	t.Helper()

	queue := "test_" + strings.ReplaceAll(
		uuid.NewString(),
		"-",
		"",
	)

	// Redirect only jobs created by this fixture.
	// The queue change is part of the enqueue transaction.
	f.service.producer = operationEnqueueFunc(
		func(
			ctx context.Context,
			tx *sql.Tx,
			operationID uuid.UUID,
		) (int64, error) {
			jobID, err := f.producer.EnqueueOperationTx(
				ctx,
				tx,
				operationID,
			)
			if err != nil {
				return 0, err
			}

			_, err = tx.ExecContext(
				ctx,
				`UPDATE public.river_job
				 SET queue = $1
				 WHERE id = $2`,
				queue,
				jobID,
			)
			if err != nil {
				return 0, err
			}

			return jobID, nil
		},
	)

	workers := river.NewWorkers()

	if err := river.AddWorkerSafely[jobs.OperationArgs](
		workers,
		worker,
	); err != nil {
		t.Fatal(err)
	}

	client, err := river.NewClient(
		riverdatabasesql.New(f.store.SQLDB()),
		&river.Config{
			Schema:                 "public",
			PollOnly:               true,
			FetchOnlyKnownKinds:    true,
			LeaderElectionDisabled: true,
			FetchPollInterval:      time.Second,
			JobTimeout:             time.Minute,
			RescueStuckJobsAfter:   2 * time.Minute,
			RetryPolicy:            workerTestRetryPolicy{},

			Queues: map[string]river.QueueConfig{
				queue: {
					MaxWorkers: 2,
				},
			},

			Workers: workers,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := client.Start(f.ctx); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(
			context.Background(),
			15*time.Second,
		)
		defer cancel()

		if err := client.StopAndCancel(ctx); err != nil {
			t.Errorf("stop worker: %v", err)
			return
		}

		_, err := f.store.SQLDB().ExecContext(
			ctx,
			"DELETE FROM public.river_queue WHERE name = $1",
			queue,
		)
		if err != nil {
			t.Errorf("remove test queue: %v", err)
		}
	})

	return client
}

func waitForWorkerResult(
	t *testing.T,
	f operationFixture,
	client *river.Client[*sql.Tx],
	operationID uuid.UUID,
	jobID int64,
	expectedStatus Status,
	expectedJobState rivertype.JobState,
	expectedJobAttempt int,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		f.ctx,
		20*time.Second,
	)
	defer cancel()

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		record, err := f.store.Client.Operation.Get(
			ctx,
			operationID,
		)
		if err != nil {
			t.Fatal(err)
		}

		job, err := client.JobGet(ctx, jobID)
		if err != nil {
			t.Fatal(err)
		}

		if Status(record.Status) == expectedStatus &&
			job.State == expectedJobState &&
			job.Attempt == expectedJobAttempt {
			return
		}

		select {
		case <-ctx.Done():
			t.Fatalf(
				"operation status=%s, job state=%s, attempt=%d; expected %s, %s, %d",
				record.Status,
				job.State,
				job.Attempt,
				expectedStatus,
				expectedJobState,
				expectedJobAttempt,
			)

		case <-ticker.C:
		}
	}
}

func TestOperationWorkerIntegration(t *testing.T) {
	f := newOperationFixture(t)

	worker, err := NewWorker(f.service)
	if err != nil {
		t.Fatal(err)
	}

	var executions atomic.Int32

	worker.execute = func(
		ctx context.Context,
		execution Execution,
	) error {
		executions.Add(1)

		return executeOperation(ctx, execution)
	}

	client := newTestWorkerClient(t, f, worker)

	t.Log("enqueueing operation for a running River worker")

	record := createExecutionTestOperation(t, f)

	waitForWorkerResult(
		t,
		f,
		client,
		record.ID,
		record.RiverJobID,
		StatusSucceeded,
		rivertype.JobStateCompleted,
		1,
	)

	current, err := f.store.Client.Operation.Get(
		f.ctx,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if current.AttemptCount != 1 {
		t.Fatalf(
			"expected one attempt, got %d",
			current.AttemptCount,
		)
	}

	if current.FinishedAt == nil {
		t.Fatal("expected operation completion timestamp")
	}

	if current.RunToken != nil {
		t.Fatal("execution token was not cleared")
	}

	if executions.Load() != 1 {
		t.Fatal("expected exactly one handler execution")
	}

	t.Log("redelivering an already completed operation")

	if _, err := client.JobRetry(
		f.ctx,
		record.RiverJobID,
	); err != nil {
		t.Fatal(err)
	}

	waitForWorkerResult(
		t,
		f,
		client,
		record.ID,
		record.RiverJobID,
		StatusSucceeded,
		rivertype.JobStateCompleted,
		2,
	)

	if executions.Load() != 1 {
		t.Fatal("completed operation was executed again")
	}

	current, err = f.store.Client.Operation.Get(
		f.ctx,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if current.AttemptCount != 1 {
		t.Fatal("duplicate delivery changed operation attempt count")
	}
}

func TestOperationWorkerRetryIntegration(t *testing.T) {
	f := newOperationFixture(t)

	worker, err := NewWorker(f.service)
	if err != nil {
		t.Fatal(err)
	}

	var executions atomic.Int32

	worker.execute = func(
		ctx context.Context,
		execution Execution,
	) error {
		if executions.Add(1) == 1 {
			return errors.New("simulated transient failure")
		}

		return executeOperation(ctx, execution)
	}

	client := newTestWorkerClient(t, f, worker)

	record := createExecutionTestOperation(t, f)

	t.Log("waiting for first execution failure")

	waitForWorkerResult(
		t,
		f,
		client,
		record.ID,
		record.RiverJobID,
		StatusRetrying,
		rivertype.JobStateRetryable,
		1,
	)

	current, err := f.store.Client.Operation.Get(
		f.ctx,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if current.ErrorCode != ErrorCodeExecutionFailed {
		t.Fatalf(
			"unexpected error code: %s",
			current.ErrorCode,
		)
	}

	if current.FinishedAt != nil {
		t.Fatal("retrying operation must not be finished")
	}

	t.Log("making the failed job available for retry")

	if _, err := client.JobRetry(
		f.ctx,
		record.RiverJobID,
	); err != nil {
		t.Fatal(err)
	}

	waitForWorkerResult(
		t,
		f,
		client,
		record.ID,
		record.RiverJobID,
		StatusSucceeded,
		rivertype.JobStateCompleted,
		2,
	)

	current, err = f.store.Client.Operation.Get(
		f.ctx,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if current.AttemptCount != 2 {
		t.Fatal("expected two operation attempts")
	}

	if current.ErrorCode != "" {
		t.Fatal("successful retry must clear the error code")
	}

	if executions.Load() != 2 {
		t.Fatal("expected exactly two handler executions")
	}
}
