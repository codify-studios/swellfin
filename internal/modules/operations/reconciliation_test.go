package operations

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river/rivertype"

	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

type reconciliationTestProducer struct {
	operationEnqueuer
	operationReconcileQueue
}

func configureReconciliationTestProducer(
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

	f.service.producer = reconciliationTestProducer{
		operationEnqueuer:       f.service.producer,
		operationReconcileQueue: producer,
	}

	return producer
}

func TestOperationReconciliationIntegration(t *testing.T) {
	tests := []struct {
		name      string
		jobState  rivertype.JobState
		attempt   int
		missing   bool
		want      Status
		errorCode string
		changed   bool
	}{
		{
			name:     "available job remains queued",
			jobState: rivertype.JobStateAvailable,
			want:     StatusQueued,
		},
		{
			name:     "externally canceled job",
			jobState: rivertype.JobStateCancelled,
			want:     StatusCanceled,
			changed:  true,
		},
		{
			name:      "missing job",
			missing:   true,
			want:      StatusFailed,
			errorCode: ErrorCodeJobMissing,
			changed:   true,
		},
		{
			name:      "discarded job",
			jobState:  rivertype.JobStateDiscarded,
			attempt:   jobs.OperationMaxAttempts,
			want:      StatusFailed,
			errorCode: ErrorCodeAttemptsExhausted,
			changed:   true,
		},
		{
			name:      "inconsistent completed job",
			jobState:  rivertype.JobStateCompleted,
			attempt:   1,
			want:      StatusFailed,
			errorCode: ErrorCodeJobStateMismatch,
			changed:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newOperationFixture(t)

			producer := configureReconciliationTestProducer(
				t,
				f,
			)

			record := createExecutionTestOperation(t, f)

			if tt.missing {
				_, err := f.store.SQLDB().ExecContext(
					f.ctx,
					"DELETE FROM public.river_job WHERE id = $1",
					record.RiverJobID,
				)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				_, err := f.store.SQLDB().ExecContext(
					f.ctx,
					`UPDATE public.river_job
					 SET state = $2::text::public.river_job_state,
                         attempt = $3::smallint,
                         finalized_at = CASE
                            WHEN $2::text IN (
                                 'completed',
                                 'cancelled',
                                 'discarded'
                            )
                            THEN now()
                            ELSE NULL
                        END,
                        attempted_at = CASE
                            WHEN $3::smallint > 0 THEN now()
                            ELSE NULL
                        END
					WHERE id = $1`,
					record.RiverJobID,
					string(tt.jobState),
					tt.attempt,
				)
				if err != nil {
					t.Fatal(err)
				}
			}

			cutoff := time.Now().Add(time.Second)

			changed, err := f.service.reconcileOperation(
				f.ctx,
				producer,
				record.ID,
				cutoff,
			)
			if err != nil {
				t.Fatal(err)
			}

			if changed != tt.changed {
				t.Fatalf(
					"expected changed=%t, got %t",
					tt.changed,
					changed,
				)
			}

			current, err := f.store.Client.Operation.Get(
				f.ctx,
				record.ID,
			)
			if err != nil {
				t.Fatal(err)
			}

			if Status(current.Status) != tt.want {
				t.Fatalf(
					"expected status=%s, got %s",
					tt.want,
					current.Status,
				)
			}

			if current.ErrorCode != tt.errorCode {
				t.Fatalf(
					"expected error code=%q, got %q",
					tt.errorCode,
					current.ErrorCode,
				)
			}

			if tt.want.IsTerminal() &&
				current.FinishedAt == nil {
				t.Fatal("terminal operation has no completion timestamp")
			}

			if current.RunToken != nil {
				t.Fatal("unexpected execution token")
			}

			changed, err = f.service.reconcileOperation(
				f.ctx,
				producer,
				record.ID,
				cutoff,
			)
			if err != nil {
				t.Fatal(err)
			}

			if changed {
				t.Fatal("reconciliation must be idempotent")
			}
		})
	}
}

func TestOperationReconciliationRecovery(t *testing.T) {
	f := newOperationFixture(t)

	producer := configureReconciliationTestProducer(t, f)

	record := createExecutionTestOperation(t, f)

	t.Log("simulating interrupted worker execution")

	execution, err := f.service.BeginExecution(
		f.ctx,
		record.ID,
		record.RiverJobID,
		1,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !execution.ShouldRun() {
		t.Fatal("expected running execution")
	}

	// The operation is running, but its River job is available.
	// This simulates a job made available again after interruption.
	t.Log("reconciling interrupted operation")

	changed, err := f.service.reconcileOperation(
		f.ctx,
		producer,
		record.ID,
		time.Now().Add(time.Second),
	)
	if err != nil {
		t.Fatal(err)
	}

	if !changed {
		t.Fatal("expected reconciliation state change")
	}

	current, err := f.store.Client.Operation.Get(
		f.ctx,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if Status(current.Status) != StatusRetrying {
		t.Fatalf("unexpected status: %s", current.Status)
	}

	if current.ErrorCode != ErrorCodeWorkerInterrupted {
		t.Fatalf("unexpected error code: %s", current.ErrorCode)
	}

	if current.RunToken != nil {
		t.Fatal("stale execution token was not cleared")
	}

	t.Log("rejecting result from interrupted worker")

	_, err = f.service.FinishExecution(
		f.ctx,
		execution,
		OutcomeSucceeded,
	)
	if !errors.Is(err, ErrStaleExecution) {
		t.Fatalf("expected stale execution, got %v", err)
	}

	t.Log("resuming interrupted execution")

	resumed, err := f.service.BeginExecution(
		f.ctx,
		record.ID,
		record.RiverJobID,
		1,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !resumed.ShouldRun() {
		t.Fatal("expected resumed execution")
	}

	if resumed.RunToken == execution.RunToken {
		t.Fatal("resumed execution reused stale token")
	}

	status, err := f.service.FinishExecution(
		f.ctx,
		resumed,
		OutcomeSucceeded,
	)
	if err != nil {
		t.Fatal(err)
	}

	if status != StatusSucceeded {
		t.Fatalf("unexpected final status: %s", status)
	}
}

func TestOperationReconciliationCancellation(t *testing.T) {
	f := newOperationFixture(t)

	producer := configureReconciliationTestProducer(t, f)

	record := createExecutionTestOperation(t, f)

	t.Log("simulating unfinished cancellation request")

	_, err := f.store.SQLDB().ExecContext(
		f.ctx,
		`UPDATE public.operations
		 SET status = 'cancel_requested',
		     cancel_requested_at = now()
		 WHERE id = $1`,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	changed, err := f.service.reconcileOperation(
		f.ctx,
		producer,
		record.ID,
		time.Now().Add(time.Second),
	)
	if err != nil {
		t.Fatal(err)
	}

	if !changed {
		t.Fatal("expected cancellation reconciliation")
	}

	current, err := f.store.Client.Operation.Get(
		f.ctx,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if Status(current.Status) != StatusCanceled {
		t.Fatalf("unexpected operation status: %s", current.Status)
	}

	job := readCancellationTestJob(
		t,
		f,
		producer,
		record.ID,
		record.RiverJobID,
	)

	if job.State != rivertype.JobStateCancelled {
		t.Fatalf("unexpected job state: %s", job.State)
	}
}

func TestOperationReconciliationBatch(t *testing.T) {
	f := newOperationFixture(t)

	producer := configureReconciliationTestProducer(t, f)

	first := createExecutionTestOperation(t, f)
	second := createExecutionTestOperation(t, f)

	err := f.store.WithSQLTx(
		f.ctx,
		func(tx *sql.Tx) error {
			for _, item := range []struct {
				id    uuid.UUID
				jobID int64
			}{
				{first.ID, first.RiverJobID},
				{second.ID, second.RiverJobID},
			} {
				if _, err := producer.CancelOperationTx(
					f.ctx,
					tx,
					item.id,
					item.jobID,
				); err != nil {
					return err
				}
			}

			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	// Use a deliberately old timestamp so other concurrent test
	// fixtures are not selected by this reconciliation batch.
	old := time.Date(
		1970, time.January, 1,
		0, 0, 1, 0,
		time.UTC,
	)

	_, err = f.store.SQLDB().ExecContext(
		f.ctx,
		`UPDATE public.operations
		 SET updated_at = $1
		 WHERE id IN ($2, $3)`,
		old,
		first.ID,
		second.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	cutoff := old.Add(time.Minute)

	t.Log("processing first reconciliation batch")

	batch, err := f.service.ReconcileBatch(
		f.ctx,
		uuid.Nil,
		cutoff,
		1,
	)
	if err != nil {
		t.Fatal(err)
	}

	if batch.Scanned != 1 ||
		batch.Changed != 1 ||
		!batch.HasMore {
		t.Fatalf("unexpected batch result: %+v", batch)
	}

	t.Log("continuing reconciliation from cursor")

	next, err := f.service.ReconcileBatch(
		f.ctx,
		batch.NextCursor,
		cutoff,
		1,
	)
	if err != nil {
		t.Fatal(err)
	}

	if next.Scanned != 1 ||
		next.Changed != 1 {
		t.Fatalf("unexpected second batch: %+v", next)
	}

	if next.NextCursor == batch.NextCursor {
		t.Fatal("reconciliation cursor did not advance")
	}

	for _, id := range []uuid.UUID{
		first.ID,
		second.ID,
	} {
		current, err := f.store.Client.Operation.Get(
			f.ctx,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		if Status(current.Status) != StatusCanceled {
			t.Fatal("operation was not reconciled")
		}
	}

	final, err := f.service.ReconcileBatch(
		context.Background(),
		next.NextCursor,
		cutoff,
		1,
	)
	if err != nil {
		t.Fatal(err)
	}

	if final.Scanned != 0 || final.HasMore {
		t.Fatalf("expected empty batch, got %+v", final)
	}
}
