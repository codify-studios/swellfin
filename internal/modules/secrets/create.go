package secrets

import (
	"context"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
)

func (s *Service) Create(
	ctx context.Context,
	userID uuid.UUID,
	scope Scope,
	input CreateInput,
) (Summary, error) {
	ctx = ensureRequestID(ctx)

	var result Summary

	err := s.withScope(
		ctx,
		userID,
		scope,
		writeAccess,
		func(txClient *ent.Client) error {
			if err := validateCreateInput(input); err != nil {
				return err
			}

			builder := txClient.Secret.
				Create().
				SetWorkspaceID(scope.WorkspaceID).
				SetName(input.Name)

			switch scope.Type() {
			case ScopeProject:
				builder.SetProjectID(scope.ProjectID)

			case ScopeEnvironment:
				builder.SetEnvironmentID(
					scope.EnvironmentID,
				)
			}

			record, err := builder.Save(ctx)

			if database.IsConstraintError(err) {
				return ErrConflict
			}

			if err != nil {
				return err
			}

			const initialVersion int64 = 1

			if err := s.insertVersion(
				ctx,
				txClient,
				record,
				initialVersion,
				input.Value,
			); err != nil {
				return err
			}

			if err := recordAudit(
				ctx,
				txClient,
				userID,
				scope,
				record.ID,
				audit.ActionSecretCreated,
			); err != nil {
				return err
			}

			result = toSummary(
				scope,
				record,
				initialVersion,
			)

			return nil
		},
	)
	if err != nil {
		return Summary{}, err
	}

	logMutation(
		ctx,
		userID,
		scope,
		result.ID,
		audit.ActionSecretCreated,
	)

	return result, nil
}
