package secrets

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

func TestValidateScope(t *testing.T) {
	workspaceID := uuid.New()
	projectID := uuid.New()
	environmentID := uuid.New()

	tests := []struct {
		name  string
		scope Scope
		valid bool
	}{
		{
			name: "workspace scope",
			scope: Scope{
				WorkspaceID: workspaceID,
			},
			valid: true,
		},
		{
			name: "project scope",
			scope: Scope{
				WorkspaceID: workspaceID,
				ProjectID:   projectID,
			},
			valid: true,
		},
		{
			name: "environment scope",
			scope: Scope{
				WorkspaceID:   workspaceID,
				ProjectID:     projectID,
				EnvironmentID: environmentID,
			},
			valid: true,
		},
		{
			name:  "empty scope",
			scope: Scope{},
		},
		{
			name: "missing workspace for project",
			scope: Scope{
				ProjectID: projectID,
			},
		},
		{
			name: "missing workspace for environment",
			scope: Scope{
				ProjectID:     projectID,
				EnvironmentID: environmentID,
			},
		},
		{
			name: "missing project for environment",
			scope: Scope{
				WorkspaceID:   workspaceID,
				EnvironmentID: environmentID,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateScope(tt.scope)

			if tt.valid {
				if err != nil {
					t.Fatal(err)
				}

				return
			}

			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf(
					"expected invalid input, got %v",
					err,
				)
			}
		})
	}
}

func TestScopeType(t *testing.T) {
	workspace := Scope{
		WorkspaceID: uuid.New(),
	}

	if workspace.Type() != ScopeWorkspace {
		t.Fatal("expected workspace scope")
	}

	project := Scope{
		WorkspaceID: uuid.New(),
		ProjectID:   uuid.New(),
	}

	if project.Type() != ScopeProject {
		t.Fatal("expected project scope")
	}

	environment := Scope{
		WorkspaceID:   uuid.New(),
		ProjectID:     uuid.New(),
		EnvironmentID: uuid.New(),
	}

	if environment.Type() != ScopeEnvironment {
		t.Fatal("expected environment scope")
	}
}

func TestValidateSecretName(t *testing.T) {
	tests := []struct {
		name  string
		value string
		valid bool
	}{
		{
			name:  "database password",
			value: "DATABASE_PASSWORD",
			valid: true,
		},
		{
			name:  "leading underscore",
			value: "_TOKEN",
			valid: true,
		},
		{
			name:  "numeric suffix",
			value: "API_KEY_2",
			valid: true,
		},
		{
			name: "maximum length",
			value: strings.Repeat(
				"A",
				MaxSecretNameBytes,
			),
			valid: true,
		},
		{
			name:  "empty name",
			value: "",
		},
		{
			name:  "lowercase name",
			value: "database_password",
		},
		{
			name:  "leading digit",
			value: "1TOKEN",
		},
		{
			name:  "hyphen",
			value: "API-TOKEN",
		},
		{
			name:  "whitespace",
			value: "API TOKEN",
		},
		{
			name:  "leading whitespace",
			value: " API_TOKEN",
		},
		{
			name:  "trailing newline",
			value: "API_TOKEN\n",
		},
		{
			name:  "unicode",
			value: "ÜBER",
		},
		{
			name:  "null byte",
			value: "API\x00TOKEN",
		},
		{
			name: "too long",
			value: strings.Repeat(
				"A",
				MaxSecretNameBytes+1,
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateName(tt.value)

			if tt.valid {
				if err != nil {
					t.Fatal(err)
				}

				return
			}

			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf(
					"expected invalid input, got %v",
					err,
				)
			}
		})
	}
}

func TestValidateSecretValue(t *testing.T) {
	tests := []struct {
		name  string
		value []byte
		valid bool
	}{
		{
			name:  "missing value",
			value: nil,
		},
		{
			name:  "explicit empty value",
			value: []byte{},
			valid: true,
		},
		{
			name:  "normal value",
			value: []byte("example-value"),
			valid: true,
		},
		{
			name:  "multiline value",
			value: []byte("line one\nline two\n"),
			valid: true,
		},
		{
			name:  "whitespace preserved",
			value: []byte("  example-value  "),
			valid: true,
		},
		{
			name:  "binary value",
			value: []byte{0x00, 0xff, 0x01},
			valid: true,
		},
		{
			name: "maximum size",
			value: make(
				[]byte,
				encryption.MaxSecretBytes,
			),
			valid: true,
		},
		{
			name: "oversized value",
			value: make(
				[]byte,
				encryption.MaxSecretBytes+1,
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateValue(tt.value)

			if tt.valid {
				if err != nil {
					t.Fatal(err)
				}

				return
			}

			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf(
					"expected invalid input, got %v",
					err,
				)
			}
		})
	}
}

func TestValidateSecretInputs(t *testing.T) {
	err := validateCreateInput(CreateInput{
		Name:  "API_TOKEN",
		Value: []byte("example-value"),
	})
	if err != nil {
		t.Fatal(err)
	}

	err = validateCreateInput(CreateInput{
		Name:  "API_TOKEN",
		Value: nil,
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatal("missing value must be rejected")
	}

	err = validateCreateInput(CreateInput{
		Name:  "invalid-name",
		Value: []byte("example-value"),
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid name must be rejected")
	}

	err = validateUpdateValueInput(UpdateValueInput{
		Value: []byte{},
	})
	if err != nil {
		t.Fatal(err)
	}

	err = validateUpdateValueInput(UpdateValueInput{
		Value: nil,
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatal("missing update value must be rejected")
	}
}

func TestSanitizeSecretErrors(t *testing.T) {
	if sanitizeError(nil) != nil {
		t.Fatal("nil error must remain nil")
	}

	knownErrors := []error{
		ErrInvalidInput,
		ErrNotFound,
		ErrConflict,
		ErrEncryptionUnavailable,
		ErrInternal,
		workspaces.ErrAccessDenied,
		context.Canceled,
		context.DeadlineExceeded,
	}

	for _, expected := range knownErrors {
		t.Run(expected.Error(), func(t *testing.T) {
			wrapped := fmt.Errorf(
				"private diagnostic information: %w",
				expected,
			)

			actual := sanitizeError(wrapped)

			if actual != expected {
				t.Fatalf(
					"expected %v, got %v",
					expected,
					actual,
				)
			}
		})
	}

	t.Run("unknown error is sanitized", func(t *testing.T) {
		actual := sanitizeError(
			errors.New("private provider response"),
		)

		if actual != ErrInternal {
			t.Fatal("unknown error must be sanitized")
		}
	})
}
