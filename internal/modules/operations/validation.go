package operations

import (
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

var idempotencyKeyPattern = regexp.MustCompile(
	`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`,
)

type executionPolicy struct {
	maxAttempts int
	timeout     time.Duration
}

func policyForKind(
	kind Kind,
) (executionPolicy, error) {
	switch kind {
	case KindNoop:
		return executionPolicy{
			maxAttempts: jobs.OperationMaxAttempts,
			timeout:     30 * time.Second,
		}, nil

	default:
		return executionPolicy{}, fmt.Errorf(
			"%w: unsupported operation kind",
			ErrInvalidInput,
		)
	}
}

func validateCreateInput(
	workspaceID uuid.UUID,
	input CreateInput,
) (executionPolicy, error) {
	if workspaceID == uuid.Nil {
		return executionPolicy{}, fmt.Errorf(
			"%w: workspace ID is required",
			ErrInvalidInput,
		)
	}

	if !idempotencyKeyPattern.MatchString(input.IdempotencyKey) {
		return executionPolicy{}, fmt.Errorf(
			"%w: invalid idempotency key",
			ErrInvalidInput,
		)
	}

	return policyForKind(input.Kind)
}
