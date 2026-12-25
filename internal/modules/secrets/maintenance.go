package secrets

import (
	"context"
	"sort"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secret"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secretversion"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspace"
)

const (
	DefaultRewrapBatchSize = 100
	MaxRewrapBatchSize     = 1000
)

// KeySelection identifies exactly one historical wrapping key version.
// A nil WorkspaceID explicitly selects every workspace.
type KeySelection struct {
	WorkspaceID uuid.UUID
	Provider    string
	KeyID       string
	KeyVersion  uint32
}

type KeyUsage struct {
	Provider   string `json:"key_provider"`
	KeyID      string `json:"key_id"`
	KeyVersion int64  `json:"key_version"`
	References int64  `json:"count"`
}

type RewrapBatchResult struct {
	Selected       int
	Changed        int
	Unchanged      int
	Remaining      int
	RemainingKnown bool
}

func (selection KeySelection) Validate() error {
	if selection.Provider == "" ||
		len(selection.Provider) > 64 ||
		selection.KeyID == "" ||
		len(selection.KeyID) > 512 ||
		selection.KeyVersion == 0 {
		return ErrInvalidInput
	}

	return nil
}

func (selection KeySelection) matches(
	workspaceID uuid.UUID,
	version *ent.SecretVersion,
) bool {
	if version == nil {
		return false
	}

	if selection.WorkspaceID != uuid.Nil &&
		selection.WorkspaceID != workspaceID {
		return false
	}

	return version.KeyProvider == selection.Provider &&
		version.KeyID == selection.KeyID &&
		version.KeyVersion == int64(selection.KeyVersion)
}

// KeyUsage returns references grouped by wrapping key identity
// and version. Secret values and wrapped keys are not selected.
func (s *MaintenanceService) KeyUsage(
	ctx context.Context,
	workspaceID uuid.UUID,
) ([]KeyUsage, error) {
	if err := s.validateWorkspace(
		ctx,
		workspaceID,
	); err != nil {
		return nil, err
	}

	query := s.client.SecretVersion.Query()

	if workspaceID != uuid.Nil {
		query.Where(
			secretversion.HasSecretWith(
				secret.WorkspaceIDEQ(workspaceID),
			),
		)
	}

	result := make([]KeyUsage, 0)

	err := query.
		GroupBy(
			secretversion.FieldKeyProvider,
			secretversion.FieldKeyID,
			secretversion.FieldKeyVersion,
		).
		Aggregate(ent.Count()).
		Scan(ctx, &result)
	if err != nil {
		return nil, sanitizeError(err)
	}

	sort.Slice(result, func(i, j int) bool {
		a := result[i]
		b := result[j]

		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}

		if a.KeyID != b.KeyID {
			return a.KeyID < b.KeyID
		}

		return a.KeyVersion < b.KeyVersion
	})

	return result, nil
}

func (s *MaintenanceService) CountKeyReferences(
	ctx context.Context,
	selection KeySelection,
) (int, error) {
	if err := selection.Validate(); err != nil {
		return 0, err
	}

	if err := s.validateWorkspace(
		ctx,
		selection.WorkspaceID,
	); err != nil {
		return 0, err
	}

	count, err := selectedVersions(
		s.client,
		selection,
	).Count(ctx)
	if err != nil {
		return 0, sanitizeError(err)
	}

	return count, nil
}

// RewrapBatch commits each selected version independently.
//
// Successfully committed versions remain migrated if a later
// version fails. The same selection can then be retried.
func (s *MaintenanceService) RewrapBatch(
	ctx context.Context,
	selection KeySelection,
	limit int,
) (RewrapBatchResult, error) {
	var result RewrapBatchResult

	if err := selection.Validate(); err != nil {
		return result, err
	}

	if limit <= 0 || limit > MaxRewrapBatchSize {
		return result, ErrInvalidInput
	}

	if err := s.validateWorkspace(
		ctx,
		selection.WorkspaceID,
	); err != nil {
		return result, err
	}

	if s.encryption == nil {
		return result, ErrEncryptionUnavailable
	}

	ctx = ensureRequestID(ctx)

	candidates, err := selectedVersions(
		s.client,
		selection,
	).
		Order(secretversion.ByID()).
		Limit(limit).
		Select(
			secretversion.FieldID,
			secretversion.FieldSecretID,
		).
		WithSecret(
			func(query *ent.SecretQuery) {
				query.Select(
					secret.FieldID,
					secret.FieldWorkspaceID,
				)
			},
		).
		All(ctx)
	if err != nil {
		return result, sanitizeError(err)
	}

	result.Selected = len(candidates)

	var operationErr error

	for _, candidate := range candidates {
		if candidate.Edges.Secret == nil {
			operationErr = ErrInternal
			break
		}

		item, err := s.rewrapVersion(
			ctx,
			candidate.Edges.Secret.WorkspaceID,
			candidate.ID,
			&selection,
		)
		if err != nil {
			operationErr = err
			break
		}

		if item.Changed {
			result.Changed++
		} else {
			result.Unchanged++
		}
	}

	remaining, countErr := s.CountKeyReferences(
		ctx,
		selection,
	)

	if countErr == nil {
		result.Remaining = remaining
		result.RemainingKnown = true
	}

	if operationErr != nil {
		return result, operationErr
	}

	if countErr != nil {
		return result, countErr
	}

	return result, nil
}

func selectedVersions(
	client *ent.Client,
	selection KeySelection,
) *ent.SecretVersionQuery {
	query := client.SecretVersion.
		Query().
		Where(
			secretversion.KeyProviderEQ(selection.Provider),
			secretversion.KeyIDEQ(selection.KeyID),
			secretversion.KeyVersionEQ(int64(selection.KeyVersion)),
		)

	if selection.WorkspaceID != uuid.Nil {
		query.Where(
			secretversion.HasSecretWith(
				secret.WorkspaceIDEQ(selection.WorkspaceID),
			),
		)
	}

	return query
}

func (s *MaintenanceService) validateWorkspace(
	ctx context.Context,
	workspaceID uuid.UUID,
) error {
	if s == nil || s.client == nil {
		return ErrInternal
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if workspaceID == uuid.Nil {
		return nil
	}

	exists, err := s.client.Workspace.
		Query().
		Where(workspace.IDEQ(workspaceID)).
		Exist(ctx)
	if err != nil {
		return sanitizeError(err)
	}

	if !exists {
		return ErrNotFound
	}

	return nil
}
