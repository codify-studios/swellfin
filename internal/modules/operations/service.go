package operations

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/operation"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

type operationEnqueuer interface {
	EnqueueOperationTx(
		ctx context.Context,
		tx *sql.Tx,
		operationID uuid.UUID,
	) (int64, error)
}

type Service struct {
	store    *database.Store
	producer operationEnqueuer
}

func NewService(
	store *database.Store,
	producer operationEnqueuer,
) (*Service, error) {
	if store == nil ||
		store.Client == nil ||
		store.SQLDB() == nil {
		return nil, ErrOperationFailed
	}

	if producer == nil {
		return nil, ErrQueueUnavailable
	}

	return &Service{
		store:    store,
		producer: producer,
	}, nil
}

func (s *Service) Get(
	ctx context.Context,
	actorID uuid.UUID,
	workspaceID uuid.UUID,
	operationID uuid.UUID,
) (Summary, error) {
	if operationID == uuid.Nil {
		return Summary{}, ErrInvalidInput
	}

	if err := requireOperator(
		ctx,
		s.store.Client,
		actorID,
		workspaceID,
		false,
	); err != nil {
		return Summary{}, sanitizeOperationError(err)
	}

	record, err := s.store.Client.Operation.
		Query().
		Where(
			operation.IDEQ(operationID),
			operation.WorkspaceIDEQ(workspaceID),
		).
		Only(ctx)
	if ent.IsNotFound(err) {
		return Summary{}, ErrNotFound
	}

	if err != nil {
		return Summary{}, sanitizeOperationError(err)
	}

	return toSummary(record), nil
}

func requireOperator(
	ctx context.Context,
	client *ent.Client,
	actorID uuid.UUID,
	workspaceID uuid.UUID,
	lock bool,
) error {
	if actorID == uuid.Nil || workspaceID == uuid.Nil {
		return workspaces.ErrAccessDenied
	}

	query := client.WorkspaceMembership.
		Query().
		Where(
			workspacemembership.UserIDEQ(actorID),
			workspacemembership.WorkspaceIDEQ(workspaceID),
		)

	if lock {
		query.ForUpdate()
	}

	membership, err := query.Only(ctx)
	if ent.IsNotFound(err) {
		return workspaces.ErrAccessDenied
	}

	if err != nil {
		return err
	}

	switch membership.Role {
	case workspacemembership.RoleOwner,
		workspacemembership.RoleAdmin:
		return nil

	default:
		return workspaces.ErrAccessDenied
	}
}

func toSummary(record *ent.Operation) Summary {
	var requestedBy *string

	if record.RequestedBy != nil {
		value := record.RequestedBy.String()
		requestedBy = &value
	}

	return Summary{
		ID:                record.ID.String(),
		WorkspaceID:       record.WorkspaceID.String(),
		RequestedBy:       requestedBy,
		Kind:              Kind(record.Kind),
		Status:            Status(record.Status),
		AttemptCount:      record.AttemptCount,
		MaxAttempts:       record.MaxAttempts,
		TimeoutSeconds:    record.TimeoutSeconds,
		ErrorCode:         record.ErrorCode,
		CreatedAt:         record.CreatedAt,
		UpdatedAt:         record.UpdatedAt,
		StartedAt:         record.StartedAt,
		FinishedAt:        record.FinishedAt,
		CancelRequestedAt: record.CancelRequestedAt,
	}
}

func sanitizeOperationError(err error) error {
	if err == nil {
		return nil
	}

	for _, known := range []error{
		ErrInvalidInput,
		ErrNotFound,
		ErrConflict,
		ErrQueueUnavailable,
		ErrStaleExecution,
		ErrOperationFailed,
		workspaces.ErrAccessDenied,
		context.Canceled,
		context.DeadlineExceeded,
	} {
		if errors.Is(err, known) {
			return known
		}
	}

	return ErrOperationFailed
}
