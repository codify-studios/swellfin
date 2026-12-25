package secrets

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func ensureRequestID(ctx context.Context) context.Context {
	if logging.RequestID(ctx) == uuid.Nil {
		return logging.WithRequestID(ctx, uuid.New())
	}

	return ctx
}

func recordAudit(
	ctx context.Context,
	client *ent.Client,
	userID uuid.UUID,
	scope Scope,
	resourceID uuid.UUID,
	action audit.Action,
) error {
	resourceType := audit.ResourceSecret

	if action == audit.ActionSecretKeyRewrapped {
		resourceType = audit.ResourceSecretVersion
	}

	return audit.NewService(client).Record(
		ctx,
		audit.Event{
			WorkspaceID:  scope.WorkspaceID,
			ActorType:    auditevent.ActorTypeUser,
			ActorID:      userID,
			Action:       action,
			ResourceType: resourceType,
			ResourceID:   resourceID,
			Outcome:      auditevent.OutcomeSuccess,
		},
	)
}

func logMutation(
	ctx context.Context,
	userID uuid.UUID,
	scope Scope,
	secretID string,
	action audit.Action,
) {
	slog.InfoContext(
		ctx,
		"secret mutation committed",
		"action", string(action),
		"workspace_id", scope.WorkspaceID.String(),
		"scope", string(scope.Type()),
		"secret_id", secretID,
		"actor_id", userID.String(),
	)
}
