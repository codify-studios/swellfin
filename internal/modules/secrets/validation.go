package secrets

import (
	"regexp"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

const MaxSecretNameBytes = 128

var secretNamePattern = regexp.MustCompile(
	`^[A-Z_][A-Z0-9_]{0,127}$`,
)

func validateScope(scope Scope) error {
	if scope.WorkspaceID == uuid.Nil {
		return ErrInvalidInput
	}

	if scope.EnvironmentID != uuid.Nil &&
		scope.ProjectID == uuid.Nil {
		return ErrInvalidInput
	}

	return nil
}

func validateName(name string) error {
	if len(name) == 0 ||
		len(name) > MaxSecretNameBytes ||
		!secretNamePattern.MatchString(name) {
		return ErrInvalidInput
	}

	return nil
}

func validateValue(value []byte) error {
	if value == nil ||
		len(value) > encryption.MaxSecretBytes {
		return ErrInvalidInput
	}

	return nil
}

func validateCreateInput(input CreateInput) error {
	if err := validateName(input.Name); err != nil {
		return err
	}

	return validateValue(input.Value)
}

func validateUpdateValueInput(input UpdateValueInput) error {
	return validateValue(input.Value)
}
