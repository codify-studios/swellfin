package secrets

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
)

func (s *Service) Disable(
	ctx context.Context,
	userID uuid.UUID,
	scope Scope,
	secretID uuid.UUID,
) (MutationResult, error) {
	return s.setDisabled(
		ctx,
		userID,
		scope,
		secretID,
		true,
	)
}

func (s *Service) Enable(
	ctx context.Context,
	userID uuid.UUID,
	scope Scope,
	secretID uuid.UUID,
) (MutationResult, error) {
	return s.setDisabled(
		ctx,
		userID,
		scope,
		secretID,
		false,
	)
}

func (s *Service) setDisabled(
	ctx context.Context,
	userID uuid.UUID,
	scope Scope,
	secretID uuid.UUID,
	disabled bool,
) (MutationResult, error) {
	if secretID == uuid.Nil {
		return MutationResult{}, ErrInvalidInput
	}

	ctx = ensureRequestID(ctx)

	action := audit.ActionSecretEnabled

	if disabled {
		action = audit.ActionSecretDisabled
	}

	var result MutationResult

	err := s.withScope(
		ctx,
		userID,
		scope,
		writeAccess,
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

			version, err := currentVersion(
				ctx,
				txClient,
				record.ID,
			)
			if err != nil {
				return err
			}

			currentlyDisabled := record.DisabledAt != nil

			if currentlyDisabled == disabled {
				result = MutationResult{
					Secret: toSummary(
						scope,
						record,
						version,
					),
					Changed: false,
				}

				return nil
			}

			now := time.Now().UTC()

			builder := txClient.Secret.
				UpdateOneID(record.ID).
				SetUpdatedAt(now)

			if disabled {
				builder.SetDisabledAt(now)
			} else {
				builder.ClearDisabledAt()
			}

			record, err = builder.Save(ctx)
			if err != nil {
				return err
			}

			if err := recordAudit(
				ctx,
				txClient,
				userID,
				scope,
				record.ID,
				action,
			); err != nil {
				return err
			}

			result = MutationResult{
				Secret: toSummary(
					scope,
					record,
					version,
				),
				Changed: true,
			}

			return nil
		},
	)
	if err != nil {
		return MutationResult{}, err
	}

	if result.Changed {
		logMutation(
			ctx,
			userID,
			scope,
			result.Secret.ID,
			action,
		)
	}

	return result, nil
}
