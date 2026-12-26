package operations

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/operation"
	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

type operationEnqueueFunc func(
	context.Context,
	*sql.Tx,
	uuid.UUID,
) (int64, error)

func (fn operationEnqueueFunc) EnqueueOperationTx(
	ctx context.Context,
	tx *sql.Tx,
	operationID uuid.UUID,
) (int64, error) {
	return fn(ctx, tx, operationID)
}

func TestOperationCreateIntegration(t *testing.T) {
	f := newOperationFixture(t)

	input := CreateInput{
		Kind:           KindNoop,
		IdempotencyKey: "request-" + uuid.NewString(),
	}

	t.Log("rejecting unauthorized operation creation")

	for _, actorID := range []uuid.UUID{
		uuid.Nil,
		f.memberID,
		f.viewerID,
		f.outsiderID,
	} {
		_, err := f.service.Create(
			f.ctx,
			actorID,
			f.workspaceID,
			input,
		)
		if !errors.Is(err, workspaces.ErrAccessDenied) {
			t.Fatalf("expected access denied, got %v", err)
		}
	}

	if len(f.producer.operationIDs()) != 0 {
		t.Fatal("unauthorized requests enqueued jobs")
	}

	t.Log("creating a durable operation")

	created, err := f.service.Create(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		input,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !created.Created {
		t.Fatal("expected a new operation")
	}

	if created.Operation.Status != StatusQueued {
		t.Fatalf("unexpected status: %s", created.Operation.Status)
	}

	if created.Operation.AttemptCount != 0 {
		t.Fatal("unexpected initial attempt count")
	}

	if created.Operation.MaxAttempts != jobs.OperationMaxAttempts {
		t.Fatal("unexpected maximum attempts")
	}

	if created.Operation.TimeoutSeconds != 30 {
		t.Fatal("unexpected operation timeout")
	}

	operationID, err := uuid.Parse(created.Operation.ID)
	if err != nil {
		t.Fatal(err)
	}

	if count := f.jobCount(t, operationID); count != 1 {
		t.Fatalf("expected one job, got %d", count)
	}

	t.Log("authorizing operation reads")

	record, err := f.service.Get(
		f.ctx,
		f.adminID,
		f.workspaceID,
		operationID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if record.ID != created.Operation.ID {
		t.Fatal("unexpected operation ID")
	}

	for _, actorID := range []uuid.UUID{
		f.memberID,
		f.viewerID,
		f.outsiderID,
	} {
		_, err := f.service.Get(
			f.ctx,
			actorID,
			f.workspaceID,
			operationID,
		)
		if !errors.Is(err, workspaces.ErrAccessDenied) {
			t.Fatalf("expected access denied, got %v", err)
		}
	}

	t.Log("enforcing workspace isolation")

	_, err = f.service.Get(
		f.ctx,
		f.ownerID,
		f.foreignWorkspaceID,
		operationID,
	)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected operation not found, got %v", err)
	}

	t.Log("returning an existing operation for duplicate requests")

	duplicate, err := f.service.Create(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		input,
	)
	if err != nil {
		t.Fatal(err)
	}

	if duplicate.Created {
		t.Fatal("duplicate operation created")
	}

	if duplicate.Operation.ID != created.Operation.ID {
		t.Fatal("duplicate returned a different operation")
	}

	if len(f.producer.operationIDs()) != 1 {
		t.Fatal("duplicate request attempted another enqueue")
	}

	t.Log("rejecting idempotency key reuse by another actor")

	_, err = f.service.Create(
		f.ctx,
		f.adminID,
		f.workspaceID,
		input,
	)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected operation conflict, got %v", err)
	}

	t.Log("allowing independent idempotency keys across workspaces")

	foreign, err := f.service.Create(
		f.ctx,
		f.ownerID,
		f.foreignWorkspaceID,
		input,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !foreign.Created ||
		foreign.Operation.ID == created.Operation.ID {
		t.Fatal("expected independent foreign workspace operation")
	}
}

func TestOperationConcurrentCreate(t *testing.T) {
	f := newOperationFixture(t)

	const requests = 8

	input := CreateInput{
		Kind:           KindNoop,
		IdempotencyKey: "concurrent-" + uuid.NewString(),
	}

	type response struct {
		result CreateResult
		err    error
	}

	responses := make(chan response, requests)
	start := make(chan struct{})

	var wg sync.WaitGroup

	for range requests {
		wg.Add(1)

		go func() {
			defer wg.Done()

			<-start

			result, err := f.service.Create(
				f.ctx,
				f.ownerID,
				f.workspaceID,
				input,
			)

			responses <- response{
				result: result,
				err:    err,
			}
		}()
	}

	close(start)

	wg.Wait()
	close(responses)

	var expectedID string
	createdCount := 0

	for response := range responses {
		if response.err != nil {
			t.Fatal(response.err)
		}

		if response.result.Created {
			createdCount++
		}

		if expectedID == "" {
			expectedID = response.result.Operation.ID
		}

		if response.result.Operation.ID != expectedID {
			t.Fatal("concurrent requests returned different IDs")
		}
	}

	if createdCount != 1 {
		t.Fatalf(
			"expected one created operation, got %d",
			createdCount,
		)
	}

	operationID, err := uuid.Parse(expectedID)
	if err != nil {
		t.Fatal(err)
	}

	if count := f.jobCount(t, operationID); count != 1 {
		t.Fatalf("expected one River job, got %d", count)
	}

	if len(f.producer.operationIDs()) != 1 {
		t.Fatal("concurrent requests attempted duplicate enqueue")
	}
}

func TestOperationCreateRollback(t *testing.T) {
	f := newOperationFixture(t)

	tests := []struct {
		name         string
		queueFailure bool
	}{
		{
			name:         "queue failure after insertion",
			queueFailure: true,
		},
		{
			name: "operation persistence failure after enqueue",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var operationID uuid.UUID

			failingProducer := operationEnqueueFunc(
				func(
					ctx context.Context,
					tx *sql.Tx,
					id uuid.UUID,
				) (int64, error) {
					operationID = id

					_, err := f.producer.EnqueueOperationTx(
						ctx,
						tx,
						id,
					)
					if err != nil {
						return 0, err
					}

					if test.queueFailure {
						return 0, errors.New(
							"simulated provider failure",
						)
					}

					// Zero is rejected by the Operation schema.
					return 0, nil
				},
			)

			service, err := NewService(f.store, failingProducer)
			if err != nil {
				t.Fatal(err)
			}

			input := CreateInput{
				Kind:           KindNoop,
				IdempotencyKey: "rollback-" + uuid.NewString(),
			}

			_, err = service.Create(
				f.ctx,
				f.ownerID,
				f.workspaceID,
				input,
			)
			if err == nil {
				t.Fatal("expected operation creation failure")
			}

			if test.queueFailure &&
				!errors.Is(err, ErrQueueUnavailable) {
				t.Fatalf("unexpected queue error: %v", err)
			}

			if operationID == uuid.Nil {
				t.Fatal("operation was not attempted")
			}

			exists, err := f.store.Client.Operation.
				Query().
				Where(operation.IDEQ(operationID)).
				Exist(f.ctx)
			if err != nil {
				t.Fatal(err)
			}

			if exists {
				t.Fatal("failed operation was persisted")
			}

			if count := f.jobCount(t, operationID); count != 0 {
				t.Fatalf("expected zero jobs, got %d", count)
			}

			retried, err := f.service.Create(
				f.ctx,
				f.ownerID,
				f.workspaceID,
				input,
			)
			if err != nil {
				t.Fatal(err)
			}

			if !retried.Created {
				t.Fatal("expected successful retry")
			}
		})
	}
}
