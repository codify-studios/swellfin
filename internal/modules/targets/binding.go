package targets

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
)

// LockForBinding validates and locks the target in the caller's existing
// transaction. The caller must authorize the environment mutation and hold
// its project/environment locks before calling this function, and must
// persist the binding within that same transaction.
//
// The target lock serializes new bindings with target archival. This helper
// never independently authorizes access and must not be used as an RPC entry
// point.
func LockForBinding(
	ctx context.Context,
	txClient *ent.Client,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
) error {
	if workspaceID == uuid.Nil || targetID == uuid.Nil {
		return ErrInvalidInput
	}

	record, err := findTarget(ctx, txClient, workspaceID, targetID, true)
	if err != nil {
		return err
	}

	if record.ArchivedAt != nil {
		return fmt.Errorf("%w: target is archived", ErrConflict)
	}

	if !isSupportedProvider(Provider(record.Provider)) {
		return fmt.Errorf("%w: target provider is unsupported", ErrConflict)
	}

	return nil
}
