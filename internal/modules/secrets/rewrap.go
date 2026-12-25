package secrets

import (
	"bytes"
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/environment"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secret"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secretversion"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

// MaintenanceService is restricted to administrative infrastructure
// operations. Never expose it directly through public RPC methods.
type MaintenanceService struct {
	client     *ent.Client
	encryption *encryption.Service
}

type RewrapResult struct {
	WorkspaceID        uuid.UUID
	SecretID           uuid.UUID
	VersionID          uuid.UUID
	PreviousKeyVersion uint32
	KeyVersion         uint32
	Changed            bool
}

func NewMaintenanceService(
	client *ent.Client,
	encryptionService *encryption.Service,
) *MaintenanceService {
	return &MaintenanceService{
		client:     client,
		encryption: encryptionService,
	}
}

func (s *MaintenanceService) RewrapVersion(
	ctx context.Context,
	workspaceID uuid.UUID,
	versionID uuid.UUID,
) (RewrapResult, error) {
	return s.rewrapVersion(
		ctx,
		workspaceID,
		versionID,
		nil,
	)
}

// rewrapVersion updates only the wrapped data encryption key.
//
// When a selection is provided, it is checked again after acquiring
// the resource locks. Stale batch candidates are not modified.
func (s *MaintenanceService) rewrapVersion(
	ctx context.Context,
	workspaceID uuid.UUID,
	versionID uuid.UUID,
	selection *KeySelection,
) (RewrapResult, error) {
	if workspaceID == uuid.Nil ||
		versionID == uuid.Nil {
		return RewrapResult{}, ErrInvalidInput
	}

	if s == nil || s.client == nil {
		return RewrapResult{}, ErrInternal
	}

	if s.encryption == nil {
		return RewrapResult{}, ErrEncryptionUnavailable
	}

	ctx = ensureRequestID(ctx)

	var result RewrapResult

	err := database.WithTx(
		ctx,
		s.client,
		func(txClient *ent.Client) error {
			versionRef, err := txClient.SecretVersion.
				Query().
				Where(
					secretversion.IDEQ(versionID),
					secretversion.HasSecretWith(
						secret.WorkspaceIDEQ(workspaceID),
					),
				).
				Select(
					secretversion.FieldSecretID,
				).
				Only(ctx)

			if ent.IsNotFound(err) {
				return ErrNotFound
			}

			if err != nil {
				return err
			}

			record, err := lockMaintenanceSecret(
				ctx,
				txClient,
				workspaceID,
				versionRef.SecretID,
			)
			if err != nil {
				return err
			}

			version, err := txClient.SecretVersion.
				Query().
				Where(
					secretversion.IDEQ(versionID),
					secretversion.SecretIDEQ(record.ID),
				).
				ForUpdate().
				Only(ctx)

			if ent.IsNotFound(err) {
				return ErrNotFound
			}

			if err != nil {
				return err
			}

			original, err := envelopeFromVersion(version)
			if err != nil {
				return err
			}

			result = RewrapResult{
				WorkspaceID:        record.WorkspaceID,
				SecretID:           record.ID,
				VersionID:          version.ID,
				PreviousKeyVersion: original.WrappedKey.Version,
				KeyVersion:         original.WrappedKey.Version,
				Changed:            false,
			}

			if selection != nil &&
				!selection.matches(
					record.WorkspaceID,
					version,
				) {
				return nil
			}

			updated, err := s.encryption.Rewrap(
				ctx,
				encryptionBinding(record, version.ID),
				original,
			)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}

				return ErrEncryptionUnavailable
			}

			if original.FormatVersion != updated.FormatVersion ||
				original.Algorithm != updated.Algorithm ||
				!bytes.Equal(
					original.Ciphertext,
					updated.Ciphertext,
				) {
				return ErrInternal
			}

			sameKey := original.WrappedKey.Ref ==
				updated.WrappedKey.Ref

			if sameKey {
				if updated.WrappedKey.Version <
					original.WrappedKey.Version {
					return ErrConflict
				}

				if updated.WrappedKey.Version ==
					original.WrappedKey.Version {
					return nil
				}
			}

			err = txClient.SecretVersion.
				UpdateOneID(version.ID).
				SetKeyProvider(updated.WrappedKey.Ref.Provider).
				SetKeyID(updated.WrappedKey.Ref.KeyID).
				SetKeyVersion(int64(updated.WrappedKey.Version)).
				SetWrappedKey(updated.WrappedKey.Ciphertext).
				SetRewrappedAt(time.Now().UTC()).
				Exec(ctx)
			if err != nil {
				return err
			}

			err = audit.NewService(txClient).Record(
				ctx,
				audit.Event{
					WorkspaceID:  record.WorkspaceID,
					ActorType:    auditevent.ActorTypeSystem,
					Action:       audit.ActionSecretKeyRewrapped,
					ResourceType: audit.ResourceSecretVersion,
					ResourceID:   version.ID,
					Outcome:      auditevent.OutcomeSuccess,
				},
			)
			if err != nil {
				return err
			}

			result.KeyVersion = updated.WrappedKey.Version
			result.Changed = true

			return nil
		},
	)
	if err != nil {
		return RewrapResult{}, sanitizeError(err)
	}

	if result.Changed {
		slog.InfoContext(
			ctx,
			"secret key rewrap committed",
			"action", string(audit.ActionSecretKeyRewrapped),
			"workspace_id", result.WorkspaceID.String(),
			"secret_id", result.SecretID.String(),
			"secret_version_id", result.VersionID.String(),
			"actor_type", string(auditevent.ActorTypeSystem),
			"previous_key_version", result.PreviousKeyVersion,
			"key_version", result.KeyVersion,
		)
	}

	return result, nil
}

func lockMaintenanceSecret(
	ctx context.Context,
	client *ent.Client,
	workspaceID uuid.UUID,
	secretID uuid.UUID,
) (*ent.Secret, error) {
	record, err := client.Secret.
		Query().
		Where(
			secret.IDEQ(secretID),
			secret.WorkspaceIDEQ(workspaceID),
		).
		Only(ctx)

	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}

	if err != nil {
		return nil, err
	}

	if record.ProjectID != nil &&
		record.EnvironmentID != nil {
		return nil, ErrInternal
	}

	scope := Scope{
		WorkspaceID: workspaceID,
	}

	if record.ProjectID != nil {
		scope.ProjectID = *record.ProjectID
	}

	if record.EnvironmentID != nil {
		environmentRef, err := client.Environment.
			Query().
			Where(
				environment.IDEQ(*record.EnvironmentID),
				environment.HasProjectWith(
					project.WorkspaceIDEQ(workspaceID),
				),
			).
			Only(ctx)

		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}

		if err != nil {
			return nil, err
		}

		scope.ProjectID = environmentRef.ProjectID
		scope.EnvironmentID = environmentRef.ID
	}

	if err := validateScope(scope); err != nil {
		return nil, err
	}

	// Maintenance also processes archived parents.
	// Resource ownership and lock ordering remain enforced.
	if err := lockScopeParents(
		ctx,
		client,
		scope,
		true,
		false,
	); err != nil {
		return nil, err
	}

	return findSecret(
		ctx,
		client,
		scope,
		secretID,
		true,
	)
}

func envelopeFromVersion(
	record *ent.SecretVersion,
) (encryption.Envelope, error) {
	if record == nil ||
		record.KeyVersion <= 0 ||
		record.KeyVersion > int64(^uint32(0)) {
		return encryption.Envelope{}, ErrInternal
	}

	return encryption.Envelope{
		FormatVersion: record.FormatVersion,
		Algorithm:     record.Algorithm,
		Ciphertext:    record.Ciphertext,
		WrappedKey: encryption.WrappedKey{
			Ref: encryption.KeyRef{
				Provider: record.KeyProvider,
				KeyID:    record.KeyID,
			},
			Version:    uint32(record.KeyVersion),
			Ciphertext: record.WrappedKey,
		},
	}, nil
}
