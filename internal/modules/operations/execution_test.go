package operations

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/operation"
)

func createExecutionTestOperation(
	t *testing.T,
	f operationFixture,
) *ent.Operation {
	t.Helper()

	result, err := f.service.Create(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		CreateInput{
			Kind:           KindNoop,
			IdempotencyKey: "execution-" + uuid.NewString(),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	id, err := uuid.Parse(result.Operation.ID)
	if err != nil {
		t.Fatal(err)
	}

	record, err := f.store.Client.Operation.Get(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}

	return record
}

func TestOperationExecutionSuccess(t *testing.T) {
	f := newOperationFixture(t)
	record := createExecutionTestOperation(t, f)

	t.Log("rejecting unrelated River job")

	_, err := f.service.BeginExecution(
		f.ctx,
		record.ID,
		record.RiverJobID+1,
		1,
	)
	if !errors.Is(err, ErrStaleExecution) {
		t.Fatalf("expected stale execution, got %v", err)
	}

	t.Log("starting first execution attempt")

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
		t.Fatal("expected runnable execution")
	}

	if execution.Timeout != 30*time.Second {
		t.Fatal("unexpected execution timeout")
	}

	t.Log("rejecting duplicate delivery")

	_, err = f.service.BeginExecution(
		f.ctx,
		record.ID,
		record.RiverJobID,
		1,
	)
	if !errors.Is(err, ErrStaleExecution) {
		t.Fatalf("expected stale execution, got %v", err)
	}

	t.Log("completing operation")

	status, err := f.service.FinishExecution(
		f.ctx,
		execution,
		OutcomeSucceeded,
	)
	if err != nil {
		t.Fatal(err)
	}

	if status != StatusSucceeded {
		t.Fatalf("unexpected status: %s", status)
	}

	result, err := f.store.Client.Operation.Get(
		f.ctx,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Status != operation.StatusSucceeded ||
		result.AttemptCount != 1 ||
		result.StartedAt == nil ||
		result.FinishedAt == nil ||
		result.RunToken != nil {
		t.Fatal("unexpected completed operation state")
	}

	t.Log("preventing reexecution of completed operation")

	repeated, err := f.service.BeginExecution(
		f.ctx,
		record.ID,
		record.RiverJobID,
		2,
	)
	if err != nil {
		t.Fatal(err)
	}

	if repeated.ShouldRun() ||
		repeated.Status != StatusSucceeded {
		t.Fatal("completed operation became runnable again")
	}
}

func TestOperationExecutionRetries(t *testing.T) {
	f := newOperationFixture(t)
	record := createExecutionTestOperation(t, f)

	var firstStartedAt *time.Time

	for attempt := 1; attempt <= record.MaxAttempts; attempt++ {
		execution, err := f.service.BeginExecution(
			f.ctx,
			record.ID,
			record.RiverJobID,
			attempt,
		)
		if err != nil {
			t.Fatal(err)
		}

		if !execution.ShouldRun() {
			t.Fatal("expected runnable retry")
		}

		status, err := f.service.FinishExecution(
			f.ctx,
			execution,
			OutcomeTimeout,
		)
		if err != nil {
			t.Fatal(err)
		}

		result, err := f.store.Client.Operation.Get(
			f.ctx,
			record.ID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if result.AttemptCount != attempt ||
			result.ErrorCode != ErrorCodeTimeout ||
			result.RunToken != nil ||
			result.StartedAt == nil {
			t.Fatal("unexpected execution attempt state")
		}

		if firstStartedAt == nil {
			firstStartedAt = result.StartedAt
		} else if !firstStartedAt.Equal(*result.StartedAt) {
			t.Fatal("initial start timestamp changed during retry")
		}

		if attempt < record.MaxAttempts {
			if status != StatusRetrying ||
				result.FinishedAt != nil {
				t.Fatal("expected retrying operation")
			}

			continue
		}

		if status != StatusFailed ||
			result.FinishedAt == nil {
			t.Fatal("expected terminal failed operation")
		}
	}
}

func TestOperationExecutionRecovery(t *testing.T) {
	f := newOperationFixture(t)
	record := createExecutionTestOperation(t, f)

	t.Log("starting original worker attempt")

	first, err := f.service.BeginExecution(
		f.ctx,
		record.ID,
		record.RiverJobID,
		1,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("simulating recovery after worker disappearance")

	second, err := f.service.BeginExecution(
		f.ctx,
		record.ID,
		record.RiverJobID,
		2,
	)
	if err != nil {
		t.Fatal(err)
	}

	if first.RunToken == second.RunToken {
		t.Fatal("execution token was reused")
	}

	t.Log("rejecting outdated worker result")

	_, err = f.service.FinishExecution(
		f.ctx,
		first,
		OutcomeSucceeded,
	)
	if !errors.Is(err, ErrStaleExecution) {
		t.Fatalf("expected stale execution, got %v", err)
	}

	t.Log("persisting worker interruption")

	status, err := f.service.FinishExecution(
		f.ctx,
		second,
		OutcomeInterrupted,
	)
	if err != nil {
		t.Fatal(err)
	}

	if status != StatusRetrying {
		t.Fatal("interrupted operation should remain retryable")
	}

	t.Log("resuming interrupted execution attempt")

	resumed, err := f.service.BeginExecution(
		f.ctx,
		record.ID,
		record.RiverJobID,
		2,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !resumed.ShouldRun() ||
		resumed.RunToken == second.RunToken {
		t.Fatal("expected a fresh execution token")
	}

	_, err = f.service.FinishExecution(
		f.ctx,
		second,
		OutcomeFailed,
	)
	if !errors.Is(err, ErrStaleExecution) {
		t.Fatalf("expected stale execution, got %v", err)
	}

	status, err = f.service.FinishExecution(
		f.ctx,
		resumed,
		OutcomeSucceeded,
	)
	if err != nil {
		t.Fatal(err)
	}

	if status != StatusSucceeded {
		t.Fatal("recovered execution did not succeed")
	}
}

func TestOperationConcurrentExecution(t *testing.T) {
	f := newOperationFixture(t)
	record := createExecutionTestOperation(t, f)

	type response struct {
		execution Execution
		err       error
	}

	responses := make(chan response, 2)
	start := make(chan struct{})

	var wg sync.WaitGroup

	for range 2 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			<-start

			execution, err := f.service.BeginExecution(
				f.ctx,
				record.ID,
				record.RiverJobID,
				1,
			)

			responses <- response{
				execution: execution,
				err:       err,
			}
		}()
	}

	close(start)
	wg.Wait()
	close(responses)

	var winner Execution

	successes := 0
	rejections := 0

	for response := range responses {
		switch {
		case response.err == nil:
			successes++
			winner = response.execution

		case errors.Is(response.err, ErrStaleExecution):
			rejections++

		default:
			t.Fatal(response.err)
		}
	}

	if successes != 1 ||
		rejections != 1 ||
		!winner.ShouldRun() {
		t.Fatal("expected exactly one accepted execution attempt")
	}

	status, err := f.service.FinishExecution(
		f.ctx,
		winner,
		OutcomeSucceeded,
	)
	if err != nil {
		t.Fatal(err)
	}

	if status != StatusSucceeded {
		t.Fatal("winning execution did not succeed")
	}
}

func TestOperationExecutionCancellation(t *testing.T) {
	f := newOperationFixture(t)
	record := createExecutionTestOperation(t, f)

	execution, err := f.service.BeginExecution(
		f.ctx,
		record.ID,
		record.RiverJobID,
		1,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("simulating cancellation request")

	_, err = f.store.Client.Operation.
		UpdateOneID(record.ID).
		SetStatus(operation.StatusCancelRequested).
		SetCancelRequestedAt(time.Now().UTC()).
		Save(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("acknowledging canceled execution")

	status, err := f.service.FinishExecution(
		f.ctx,
		execution,
		OutcomeSucceeded,
	)
	if err != nil {
		t.Fatal(err)
	}

	if status != StatusCanceled {
		t.Fatalf("unexpected cancellation status: %s", status)
	}

	result, err := f.store.Client.Operation.Get(
		f.ctx,
		record.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Status != operation.StatusCanceled ||
		result.FinishedAt == nil ||
		result.CancelRequestedAt == nil ||
		result.RunToken != nil {
		t.Fatal("unexpected canceled operation state")
	}
}
