package secrets

import (
	"context"
	"errors"

	"github.com/codify-studios/swellfin/internal/modules/workspaces"
)

var (
	ErrInvalidInput = errors.New("invalid secret input")
	ErrNotFound     = errors.New("secret not found")
	ErrConflict     = errors.New("secret conflict")

	ErrEncryptionUnavailable = errors.New(
		"secret encryption unavailable",
	)

	ErrInternal = errors.New(
		"secret operation failed",
	)
)

// sanitizeError deliberately removes underlying error details.
// Secret operations must not expose database parameters,
// encrypted payloads or key-provider response bodies.
func sanitizeError(err error) error {
	switch {
	case err == nil:
		return nil

	case errors.Is(err, context.Canceled):
		return context.Canceled

	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded

	case errors.Is(err, workspaces.ErrAccessDenied):
		return workspaces.ErrAccessDenied

	case errors.Is(err, ErrInvalidInput):
		return ErrInvalidInput

	case errors.Is(err, ErrNotFound):
		return ErrNotFound

	case errors.Is(err, ErrConflict):
		return ErrConflict

	case errors.Is(err, ErrEncryptionUnavailable):
		return ErrEncryptionUnavailable

	default:
		return ErrInternal
	}
}
