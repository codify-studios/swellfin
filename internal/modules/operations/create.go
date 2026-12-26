package operations

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/operation"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspace"
)

func (s *Service) Create(
	ctx context.Context,
	actorID uuid.UUID,
	workspaceID uuid.UUID,
	input CreateInput,
) (CreateResult, error) {
	policy, err := validateCreateInput(
		workspaceID,
		input,
	)
	if err != nil {
		return CreateResult{}, sanitizeOperationError(err)
	}

	var result CreateResult

	err = s.store.WithSharedTx(
		ctx,
		func(client *ent.Client, tx *sql.Tx) error {
			if err := requireOperator(
				ctx,
				client,
				actorID,
				workspaceID,
				false,
			); err != nil {
				return err
			}

			_, err := client.Workspace.
				Query().
				Where(workspace.IDEQ(workspaceID)).
				ForUpdate().
				Only(ctx)
			if ent.IsNotFound(err) {
				return workspaces.ErrAccessDenied
			}

			if err != nil {
				return err
			}

			if err := requireOperator(
				ctx,
				client,
				actorID,
				workspaceID,
				true,
			); err != nil {
				return err
			}

			existing, err := client.Operation.
				Query().
				Where(
					operation.WorkspaceIDEQ(workspaceID),
					operation.KindEQ(string(input.Kind)),
					operation.IdempotencyKeyEQ(input.IdempotencyKey),
				).
				Only(ctx)

			if err == nil {
				if existing.RequestedBy == nil ||
					*existing.RequestedBy != actorID {
					return ErrConflict
				}

				result = CreateResult{
					Operation: toSummary(existing),
					Created:   false,
				}

				return nil
			}

			if !ent.IsNotFound(err) {
				return err
			}

			operationID := uuid.New()

			jobID, err := s.producer.EnqueueOperationTx(
				ctx,
				tx,
				operationID,
			)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}

				return ErrQueueUnavailable
			}

			record, err := client.Operation.
				Create().
				SetID(operationID).
				SetWorkspaceID(workspaceID).
				SetRequestedBy(actorID).
				SetKind(string(input.Kind)).
				SetIdempotencyKey(input.IdempotencyKey).
				SetStatus(operation.StatusQueued).
				SetRiverJobID(jobID).
				SetMaxAttempts(policy.maxAttempts).
				SetTimeoutSeconds(
					int(policy.timeout / time.Second),
				).
				Save(ctx)
			if database.IsConstraintError(err) {
				return ErrConflict
			}

			if err != nil {
				return err
			}

			result = CreateResult{
				Operation: toSummary(record),
				Created:   true,
			}

			return nil
		},
	)
	if err != nil {
		return CreateResult{}, sanitizeOperationError(err)
	}

	if result.Created {
		slog.InfoContext(
			ctx,
			"operation queued",
			"operation_id", result.Operation.ID,
			"workspace_id", workspaceID.String(),
			"kind", input.Kind,
			"actor_id", actorID.String(),
		)
	}

	return result, nil
}
