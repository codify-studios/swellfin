package operations

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

func TestValidateCreateInput(t *testing.T) {
	workspaceID := uuid.New()

	tests := []struct {
		name        string
		workspaceID uuid.UUID
		kind        Kind
		key         string
		valid       bool
	}{
		{
			name:        "valid operation",
			workspaceID: workspaceID,
			kind:        KindNoop,
			key:         "request-123",
			valid:       true,
		},
		{
			name:        "maximum key length",
			workspaceID: workspaceID,
			kind:        KindNoop,
			key:         strings.Repeat("a", 128),
			valid:       true,
		},
		{
			name:        "structured key",
			workspaceID: workspaceID,
			kind:        KindNoop,
			key:         "request:main-1_2.3",
			valid:       true,
		},
		{
			name: "missing workspace",
			kind: KindNoop,
			key:  "request-123",
		},
		{
			name:        "unsupported operation",
			workspaceID: workspaceID,
			kind:        Kind("unknown"),
			key:         "request-123",
		},
		{
			name:        "empty operation kind",
			workspaceID: workspaceID,
			key:         "request-123",
		},
		{
			name:        "empty key",
			workspaceID: workspaceID,
			kind:        KindNoop,
		},
		{
			name:        "oversized key",
			workspaceID: workspaceID,
			kind:        KindNoop,
			key:         strings.Repeat("a", 129),
		},
		{
			name:        "whitespace in key",
			workspaceID: workspaceID,
			kind:        KindNoop,
			key:         "request 123",
		},
		{
			name:        "newline in key",
			workspaceID: workspaceID,
			kind:        KindNoop,
			key:         "request-123\n",
		},
		{
			name:        "unicode in key",
			workspaceID: workspaceID,
			kind:        KindNoop,
			key:         "request-ä",
		},
		{
			name:        "null byte in key",
			workspaceID: workspaceID,
			kind:        KindNoop,
			key:         "request\x00123",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			policy, err := validateCreateInput(
				test.workspaceID,
				CreateInput{
					Kind:           test.kind,
					IdempotencyKey: test.key,
				},
			)

			if !test.valid {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf(
						"expected invalid input, got %v",
						err,
					)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if policy.maxAttempts != jobs.OperationMaxAttempts {
				t.Fatalf(
					"unexpected maximum attempts: %d",
					policy.maxAttempts,
				)
			}

			if policy.timeout != 30*time.Second {
				t.Fatalf(
					"unexpected timeout: %s",
					policy.timeout,
				)
			}
		})
	}
}

func TestStatusIsTerminal(t *testing.T) {
	tests := []struct {
		status   Status
		terminal bool
	}{
		{StatusQueued, false},
		{StatusRunning, false},
		{StatusRetrying, false},
		{StatusCancelRequested, false},
		{StatusSucceeded, true},
		{StatusFailed, true},
		{StatusCanceled, true},
		{Status("unknown"), false},
	}

	for _, test := range tests {
		t.Run(string(test.status), func(t *testing.T) {
			if actual := test.status.IsTerminal(); actual != test.terminal {
				t.Fatalf(
					"expected terminal=%t, got %t",
					test.terminal,
					actual,
				)
			}
		})
	}
}
