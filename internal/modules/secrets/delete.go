package secrets

import (
	"context"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secret"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secretversion"
)

type DeleteInput struct {
	ConfirmationName string `json:"confirmationName"`
}

type DeleteResult struct {
	WorkspaceID string `json:"workspaceId"`
	SecretID    string `json:"secretId"`
}

func (s *Service) Delete(
	ctx context.Context,
	userID uuid.UUID,
	scope Scope,
	secretID uuid.UUID,
	input DeleteInput,
) (DeleteResult, error) {
	if secretID == uuid.Nil ||
		input.ConfirmationName == "" {
		return DeleteResult{}, ErrInvalidInput
	}

	ctx = ensureRequestID(ctx)

	var result DeleteResult

	err := s.withScope(
		ctx,
		userID,
		scope,
		ownerWriteAccess,
		func(txClient *ent.Client) error {
			record, err := findSecret(
				ctx,
				txClient,
				scope,
				secretID,
				true,
			)
			if err != nil {
				return err
			}

			if record.DisabledAt == nil {
				return ErrConflict
			}

			if input.ConfirmationName != record.Name {
				return ErrInvalidInput
			}

			// Remove encrypted versions explicitly. Never
			// decrypt secret values during deletion.
			_, err = txClient.SecretVersion.
				Delete().
				Where(
					secretversion.SecretIDEQ(record.ID),
				).
				Exec(ctx)
			if database.IsConstraintError(err) {
				return ErrConflict
			}

			if err != nil {
				return err
			}

			count, err := txClient.Secret.
				Delete().
				Where(
					secret.IDEQ(record.ID),
					secret.WorkspaceIDEQ(scope.WorkspaceID),
					secret.NameEQ(record.Name),
					secret.DisabledAtNotNil(),
				).
				Exec(ctx)
			if database.IsConstraintError(err) {
				return ErrConflict
			}

			if err != nil {
				return err
			}

			if count != 1 {
				return ErrConflict
			}

			// Historical audit events are retained.
			// The deletion and its audit event must commit
			// together.
			if err := recordAudit(
				ctx,
				txClient,
				userID,
				scope,
				record.ID,
				audit.ActionSecretDeleted,
			); err != nil {
				return err
			}

			result = DeleteResult{
				WorkspaceID: scope.WorkspaceID.String(),
				SecretID:    record.ID.String(),
			}

			return nil
		},
	)
	if err != nil {
		return DeleteResult{}, err
	}

	logMutation(
		ctx,
		userID,
		scope,
		result.SecretID,
		audit.ActionSecretDeleted,
	)

	return result, nil
}
